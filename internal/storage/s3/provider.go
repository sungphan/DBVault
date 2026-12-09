package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	tmtypes "github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager/types"
	sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/sungphan/DBVault/internal/storage"
	"io"
	"strings"
	"time"
)

type Provider struct {
	Client               *sdk.Client
	Bucket               string
	Namespace            storage.Namespace
	Encryption, KMSKeyID string
	PartSize             int64
	ProtectDeletes       bool
	// LockMode (GOVERNANCE or COMPLIANCE) and LockDays request Object Lock
	// retention on each new object except DBVault's own operation locks.
	LockMode string
	LockDays int
	Now      func() time.Time
}

// operationLock names the short-lived coordination objects DBVault must be able
// to delete; DBVault leaves their retention to the bucket default.
func operationLock(key string) bool {
	return key == "dbvault_chain.lock" || key == "dbvault_pitr.lock"
}

func (p *Provider) applyObjectLock(key string, input *sdk.PutObjectInput) {
	if p.LockMode == "" || operationLock(key) {
		return
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	input.ObjectLockMode = types.ObjectLockMode(p.LockMode)
	input.ObjectLockRetainUntilDate = aws.Time(now().UTC().AddDate(0, 0, p.LockDays))
	// S3 requires an integrity checksum on writes with Object Lock parameters,
	// even when the SDK is configured to send checksums only when required.
	input.ChecksumAlgorithm = types.ChecksumAlgorithmCrc32
}

func (p *Provider) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	object, err := p.Namespace.Object(key)
	if err != nil {
		return err
	}
	input := &sdk.PutObjectInput{Bucket: aws.String(p.Bucket), Key: aws.String(object), Body: r, IfNoneMatch: aws.String("*")}
	if p.Encryption != "" {
		input.ServerSideEncryption = types.ServerSideEncryption(p.Encryption)
	}
	if p.KMSKeyID != "" {
		input.SSEKMSKeyId = aws.String(p.KMSKeyID)
	}
	if size >= 0 {
		input.ContentLength = aws.Int64(size)
	}
	p.applyObjectLock(key, input)
	if size >= 0 && size < 5<<20 {
		// Small known-size objects are bounded before signing and publication;
		// this also keeps the SDK body seekable for authenticated HTTP uploads.
		b, e := io.ReadAll(io.LimitReader(r, size+1))
		if e != nil {
			return e
		}
		if int64(len(b)) != size {
			return fmt.Errorf("upload size mismatch")
		}
		input.Body = bytes.NewReader(b)
		_, err = p.Client.PutObject(ctx, input)
		return err
	}
	partSize := int64(128 << 20)
	if p.PartSize > 0 {
		partSize = p.PartSize
	}
	uploader := transfermanager.New(p.Client, func(o *transfermanager.Options) {
		o.PartSizeBytes = partSize
		// Stream anything at or above one part as multipart, as before.
		o.MultipartUploadThreshold = partSize
		o.Concurrency = 1
		// Follow the S3 client's checksum policy so S3-compatible endpoints
		// configured for "when required" keep receiving no default checksum.
		o.RequestChecksumCalculation = p.Client.Options().RequestChecksumCalculation
		// Abort incomplete multipart uploads with an independent deadline: the
		// upload context may already be cancelled when cleanup runs.
		o.FailTimeout = 10 * time.Second
	})
	_, err = uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:                    input.Bucket,
		Key:                       input.Key,
		Body:                      storage.SizedReader(r, size),
		ContentLength:             input.ContentLength,
		IfNoneMatch:               input.IfNoneMatch,
		ServerSideEncryption:      tmtypes.ServerSideEncryption(input.ServerSideEncryption),
		SSEKMSKeyID:               input.SSEKMSKeyId,
		ObjectLockMode:            tmtypes.ObjectLockMode(input.ObjectLockMode),
		ObjectLockRetainUntilDate: input.ObjectLockRetainUntilDate,
		ChecksumAlgorithm:         tmtypes.ChecksumAlgorithm(input.ChecksumAlgorithm),
	})
	return err
}
func (p *Provider) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	object, err := p.Namespace.Object(key)
	if err != nil {
		return nil, err
	}
	out, err := p.Client.GetObject(ctx, &sdk.GetObjectInput{Bucket: aws.String(p.Bucket), Key: aws.String(object)})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}
func missing(err error) bool {
	var e smithy.APIError
	return errors.As(err, &e) && (e.ErrorCode() == "NoSuchKey" || e.ErrorCode() == "NotFound")
}
func (p *Provider) Exists(ctx context.Context, key string) (bool, error) {
	object, err := p.Namespace.Object(key)
	if err != nil {
		return false, err
	}
	_, err = p.Client.HeadObject(ctx, &sdk.HeadObjectInput{Bucket: aws.String(p.Bucket), Key: aws.String(object)})
	if missing(err) {
		return false, nil
	}
	return err == nil, err
}
func (p *Provider) Delete(ctx context.Context, key string) error {
	// Object Lock permits delete markers; keep backup objects visible while releasing operation locks.
	if p.ProtectDeletes && !operationLock(key) {
		return errors.New("S3 deletion disabled by storage.s3.protect_deletes")
	}
	object, err := p.Namespace.Object(key)
	if err != nil {
		return err
	}
	_, err = p.Client.DeleteObject(ctx, &sdk.DeleteObjectInput{Bucket: aws.String(p.Bucket), Key: aws.String(object)})
	return err
}
func (p *Provider) List(ctx context.Context, prefix string) ([]storage.ObjectMetadata, error) {
	if strings.ContainsAny(prefix, "/\\\x00\r\n") {
		return nil, fmt.Errorf("list prefix must be a filename prefix")
	}
	pager := sdk.NewListObjectsV2Paginator(p.Client, &sdk.ListObjectsV2Input{Bucket: aws.String(p.Bucket), Prefix: aws.String(p.Namespace.Prefix + prefix)})
	result := []storage.ObjectMetadata{}
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range page.Contents {
			if name, ok := p.Namespace.Name(aws.ToString(o.Key)); ok {
				result = append(result, storage.ObjectMetadata{Key: name, Size: aws.ToInt64(o.Size), LastModified: aws.ToTime(o.LastModified), ETag: aws.ToString(o.ETag)})
			}
		}
	}
	return result, nil
}
