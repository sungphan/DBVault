package azure

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
	"github.com/sungphan/DBVault/internal/storage"
)

type Provider struct {
	Client    *azblob.Client
	Container string
	Namespace storage.Namespace
}

const (
	minBlockSize  int64 = 8 << 20
	maxBlockSize  int64 = 128 << 20
	maxUploadSize       = int64(blockblob.MaxBlocks) * maxBlockSize
)

var errUploadTooLarge = errors.New("Azure upload exceeds supported maximum size of 6.1 TiB")

func uploadBlockSize(size int64) (int64, error) {
	if size < 0 {
		// shortcut: unknown-size streams cap at 50,000 128 MiB blocks (~6.1 TiB); raise when larger backups are needed.
		return maxBlockSize, nil
	}
	if size > maxUploadSize {
		return 0, errUploadTooLarge
	}
	blockSize := minBlockSize
	if size > 0 {
		if required := (size-1)/int64(blockblob.MaxBlocks) + 1; required > blockSize {
			blockSize = required
		}
	}
	return blockSize, nil
}

type uploadLimitReader struct {
	r         io.Reader
	remaining int64
}

func (r *uploadLimitReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining == 0 {
		var extra [1]byte
		if n, err := r.r.Read(extra[:]); n > 0 {
			return 0, errUploadTooLarge
		} else {
			return 0, err
		}
	}
	if int64(len(p)) > r.remaining {
		p = p[:int(r.remaining)]
	}
	n, err := r.r.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func (p *Provider) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	k, err := p.Namespace.Object(key)
	if err != nil {
		return err
	}
	blockSize, err := uploadBlockSize(size)
	if err != nil {
		return err
	}
	star := azcore.ETag("*")
	if size < 0 {
		r = &uploadLimitReader{r: r, remaining: maxUploadSize}
	}
	_, err = p.Client.UploadStream(ctx, p.Container, k, storage.SizedReader(r, size), &azblob.UploadStreamOptions{BlockSize: blockSize, Concurrency: 1, AccessConditions: &blob.AccessConditions{ModifiedAccessConditions: &blob.ModifiedAccessConditions{IfNoneMatch: &star}}})
	return err
}
func (p *Provider) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	k, err := p.Namespace.Object(key)
	if err != nil {
		return nil, err
	}
	out, err := p.Client.DownloadStream(ctx, p.Container, k, nil)
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}
func (p *Provider) Exists(ctx context.Context, key string) (bool, error) {
	k, err := p.Namespace.Object(key)
	if err != nil {
		return false, err
	}
	_, err = p.Client.ServiceClient().NewContainerClient(p.Container).NewBlobClient(k).GetProperties(ctx, nil)
	var e *azcore.ResponseError
	if errors.As(err, &e) && e.ErrorCode == "BlobNotFound" {
		return false, nil
	}
	return err == nil, err
}
func (p *Provider) Delete(ctx context.Context, key string) error {
	k, err := p.Namespace.Object(key)
	if err != nil {
		return err
	}
	_, err = p.Client.DeleteBlob(ctx, p.Container, k, nil)
	var e *azcore.ResponseError
	if errors.As(err, &e) && e.ErrorCode == "BlobNotFound" {
		return nil
	}
	return err
}
func (p *Provider) List(ctx context.Context, prefix string) ([]storage.ObjectMetadata, error) {
	if strings.ContainsAny(prefix, "/\\\x00\r\n") {
		return nil, fmt.Errorf("invalid filename prefix")
	}
	full := p.Namespace.Prefix + prefix
	pager := p.Client.NewListBlobsFlatPager(p.Container, &azblob.ListBlobsFlatOptions{Prefix: &full})
	result := []storage.ObjectMetadata{}
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range page.Segment.BlobItems {
			if o.Name == nil || o.Properties == nil {
				continue
			}
			if name, ok := p.Namespace.Name(*o.Name); ok {
				m := storage.ObjectMetadata{Key: name}
				if o.Properties.ContentLength != nil {
					m.Size = *o.Properties.ContentLength
				}
				if o.Properties.LastModified != nil {
					m.LastModified = *o.Properties.LastModified
				}
				if o.Properties.ETag != nil {
					m.ETag = string(*o.Properties.ETag)
				}
				result = append(result, m)
			}
		}
	}
	return result, nil
}
