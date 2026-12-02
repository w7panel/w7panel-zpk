package attach

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

func TestLocalClientMultipartConcurrentAccess(t *testing.T) {
	client := newLocalClient(&StorageInput{Path: t.TempDir()})

	const uploadCount = 32
	errCh := make(chan error, uploadCount)
	var wg sync.WaitGroup
	for index := 0; index < uploadCount; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()

			remoteName := fmt.Sprintf("uploads/file-%d.zip", index)
			uploadID, err := client.MultipartCreateUploadId(remoteName)
			if err != nil {
				errCh <- err
				return
			}
			part, err := client.PresignUrlMultipart(remoteName, uploadID, 1)
			if err != nil {
				errCh <- err
				return
			}
			if err := os.WriteFile(part.Url, []byte("chunk"), 0o600); err != nil {
				errCh <- err
				return
			}
			if _, err := client.MultipartComplete(uploadID); err != nil {
				errCh <- err
				return
			}
			if _, err := client.PresignUrlMultipart(remoteName, uploadID, 2); err == nil {
				errCh <- fmt.Errorf("completed upload %q is still available", uploadID)
			}
		}(index)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func TestLocalClientMultipartCompleteOnlyOnce(t *testing.T) {
	client := newLocalClient(&StorageInput{Path: t.TempDir()})
	uploadID, err := client.MultipartCreateUploadId("uploads/file.zip")
	if err != nil {
		t.Fatal(err)
	}
	part, err := client.PresignUrlMultipart("uploads/file.zip", uploadID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part.Url, []byte("chunk"), 0o600); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.MultipartComplete(uploadID)
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	successes := 0
	failures := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("completion results: successes=%d failures=%d, want 1 each", successes, failures)
	}
}
