package minio

import (
	"context"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var (
	Client   *minio.Client
	Bucket   string
	Endpoint string
)

// Init initializes MinIO client
func Init(endpoint, accessKey, secretKey, bucket string, useSSL bool) error {
	var err error
	Client, err = minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return fmt.Errorf("minio new client: %w", err)
	}
	Bucket = bucket

	// Create bucket if not exists (with timeout)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	exists, err := Client.BucketExists(ctx, bucket)
	if err != nil {
		// Don't fail hard - just log warning and continue with local storage
		log.Printf("[minio] bucket check failed (will use local only): %v", err)
		Client = nil
		return nil
	}
	if !exists {
		if err := Client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			log.Printf("[minio] create bucket failed: %v", err)
			Client = nil
			return nil
		}
		log.Printf("[minio] created bucket: %s", bucket)
	}

	// Set bucket policy to public read
	policy := fmt.Sprintf(`{
		"Version": "2012-10-17",
		"Statement": [{
			"Effect": "Allow",
			"Principal": {"AWS": ["*"]},
			"Action": ["s3:GetObject"],
			"Resource": ["arn:aws:s3:::%s/*"]
		}]
	}`, bucket)
	if err := Client.SetBucketPolicy(ctx, bucket, policy); err != nil {
		log.Printf("[minio] set bucket policy failed: %v", err)
	}

	Endpoint = endpoint
	return nil
}

// Upload uploads a file to MinIO
func Upload(ctx context.Context, objectName string, reader io.Reader, size int64, contentType string) error {
	_, err := Client.PutObject(ctx, Bucket, objectName, reader, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	return err
}

// Download downloads a file from MinIO
func Download(ctx context.Context, objectName string) (io.ReadCloser, error) {
	obj, err := Client.GetObject(ctx, Bucket, objectName, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	return obj, nil
}

// Exists checks if object exists in MinIO
func Exists(ctx context.Context, objectName string) (bool, error) {
	_, err := Client.StatObject(ctx, Bucket, objectName, minio.StatObjectOptions{})
	if err != nil {
		// Check if it's a "not found" error
		if err.Error() == "The specified key does not exist." {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Delete removes an object from MinIO
func Delete(ctx context.Context, objectName string) error {
	return Client.RemoveObject(ctx, Bucket, objectName, minio.RemoveObjectOptions{})
}

// GetPresignedURL generates a presigned URL for the object
func GetPresignedURL(ctx context.Context, objectName string, expiry time.Duration) (string, error) {
	presignedURL, err := Client.PresignedGetObject(ctx, Bucket, objectName, expiry, nil)
	if err != nil {
		return "", err
	}
	return presignedURL.String(), nil
}
