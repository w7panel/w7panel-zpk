package attach

import (
	"crypto/md5"
	"fmt"
	"log"
	"os"
	"time"
)

const (
	STORAGE_TYPE_LOCAL = "local"
	STORAGE_TYPE_S3    = "s3"
)

var (
	clientMapping map[string]StorageClient
)

type StorageInput struct {
	Type      string
	Path      string
	SecretId  string
	SecretKey string
	Endpoint  string
	Region    string
	Bucket    string
	Debug     bool
}

type PresignUrl struct {
	Url      string
	Method   string
	UploadId string
}

type StorageClient interface {
	UploadByContent(remoteName string, content string) error

	PresignUrl(remoteName string) (*PresignUrl, error)
	PresignUrlMultipart(remoteName string, uploadId string, partNumber int32) (*PresignUrl, error)
	MultipartCreateUploadId(remoteName string) (string, error)
	MultipartComplete(uploadId string) (string, error)

	GetFile(remoteName string) (*os.File, error)

	GetPrivateUrl(remoteName string, expired time.Duration) (string, error)
}

func init() {
	clientMapping = make(map[string]StorageClient)
}

func NewStorageClient(input *StorageInput) StorageClient {
	var driver StorageClient
	if input.Type == STORAGE_TYPE_S3 {
		if input.SecretKey == "" || input.SecretId == "" || input.Region == "" || input.Endpoint == "" {
			log.Printf("Invalid storage s3 params \n")
			return nil
		}
		key := fmt.Sprintf("%x", md5.Sum([]byte(input.SecretId)))
		if _, ok := clientMapping[key]; ok {
			driver = clientMapping[key]
		} else {
			clientMapping[key] = newS3Client(input)
			driver = clientMapping[key]
		}
	} else if input.Type == STORAGE_TYPE_LOCAL {
		if input.Path == "" {
			log.Printf("Invalid storage local params \n")
			return nil
		}
		key := fmt.Sprintf("%x", md5.Sum([]byte(input.Path)))
		if _, ok := clientMapping[key]; ok {
			driver = clientMapping[key]
		} else {
			clientMapping[key] = newLocalClient(input)
			driver = clientMapping[key]
		}
	} else {
		panic("This storage type is not supported")
	}
	return driver
}
