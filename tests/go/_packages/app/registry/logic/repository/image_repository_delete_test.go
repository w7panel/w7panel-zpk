package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
)

type deleteTagStore struct {
	mu                sync.Mutex
	pages             [][]string
	descriptors       map[string]ocispec.Descriptor
	resolveErrors     map[string]error
	deleteErrors      map[digest.Digest]error
	tagsErr           error
	listed            bool
	resolved          []string
	deleted           []digest.Digest
	active, maxActive int
	delay             time.Duration
}

func (s *deleteTagStore) Tags(_ context.Context, _ string, fn func([]string) error) error {
	s.listed = true
	if s.tagsErr != nil {
		return s.tagsErr
	}
	for _, page := range s.pages {
		if err := fn(page); err != nil {
			return err
		}
	}
	return nil
}
func (s *deleteTagStore) enter() func() {
	s.mu.Lock()
	s.active++
	s.maxActive = max(s.maxActive, s.active)
	s.mu.Unlock()
	time.Sleep(s.delay)
	return func() { s.mu.Lock(); s.active--; s.mu.Unlock() }
}
func (s *deleteTagStore) Resolve(ctx context.Context, tag string) (ocispec.Descriptor, error) {
	defer s.enter()()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resolved = append(s.resolved, tag)
	if err := ctx.Err(); err != nil {
		return ocispec.Descriptor{}, err
	}
	if err := s.resolveErrors[tag]; err != nil {
		return ocispec.Descriptor{}, err
	}
	desc, ok := s.descriptors[tag]
	if !ok {
		return ocispec.Descriptor{}, errdef.ErrNotFound
	}
	return desc, nil
}
func (s *deleteTagStore) Delete(ctx context.Context, desc ocispec.Descriptor) error {
	defer s.enter()()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.deleted = append(s.deleted, desc.Digest)
	return s.deleteErrors[desc.Digest]
}
func TestDeleteRepositoryTagsSelection(t *testing.T) {
	shared := ocispec.Descriptor{Digest: digest.FromString("shared")}
	other := ocispec.Descriptor{Digest: digest.FromString("other")}
	for _, tc := range []struct {
		name                       string
		tags                       []string
		wantListed                 bool
		wantDeleted, wantManifests int
	}{
		{"all pages", nil, true, 3, 2},
		{"selected deduplicated tags and digest", []string{"v1", "latest", "v1"}, false, 2, 1},
		{"empty selection", []string{}, false, 0, 0},
		{"missing selected tag", []string{"missing"}, false, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &deleteTagStore{pages: [][]string{{"v1"}, {"latest", "other"}}, descriptors: map[string]ocispec.Descriptor{"v1": shared, "latest": shared, "other": other}}
			result, err := deleteRepositoryTags(context.Background(), store, tc.tags)
			if err != nil {
				t.Fatal(err)
			}
			if store.listed != tc.wantListed || len(result.DeletedTags) != tc.wantDeleted || len(store.deleted) != tc.wantManifests || len(result.FailedTags) != 0 {
				t.Fatalf("listed=%v result=%+v manifests=%v", store.listed, result, store.deleted)
			}
		})
	}
}
func TestDeleteRepositoryTagsPartialFailure(t *testing.T) {
	broken := errors.New("registry unavailable")
	shared := ocispec.Descriptor{Digest: digest.FromString("shared")}
	ok := ocispec.Descriptor{Digest: digest.FromString("ok")}
	store := &deleteTagStore{
		descriptors:   map[string]ocispec.Descriptor{"v1": shared, "latest": shared, "ok": ok},
		resolveErrors: map[string]error{"bad": broken},
		deleteErrors:  map[digest.Digest]error{shared.Digest: broken},
	}
	result, err := deleteRepositoryTags(context.Background(), store, []string{"v1", "latest", "ok", "bad"})
	if err != nil || len(result.FailedTags) != 3 || len(result.DeletedTags) != 1 || result.DeletedTags[0] != "ok" || len(store.deleted) != 2 {
		t.Fatalf("result=%+v err=%v manifests=%v", result, err, store.deleted)
	}
}
func TestDeleteRepositoryTagsListFailure(t *testing.T) {
	failure := errors.New("registry unavailable")
	store := &deleteTagStore{tagsErr: failure}
	if _, err := deleteRepositoryTags(context.Background(), store, nil); !errors.Is(err, failure) {
		t.Fatalf("error=%v", err)
	}
	store.tagsErr = errdef.ErrNotFound
	result, err := deleteRepositoryTags(context.Background(), store, nil)
	if err != nil || len(result.DeletedTags) != 0 || len(store.deleted) != 0 {
		t.Fatalf("result=%+v error=%v", result, err)
	}
}
func TestDeleteRepositoryTagsConcurrentBound(t *testing.T) {
	store := &deleteTagStore{descriptors: map[string]ocispec.Descriptor{}, delay: 2 * time.Millisecond}
	var tags []string
	for i := 0; i < 20; i++ {
		tag := fmt.Sprintf("v%d", i)
		tags = append(tags, tag)
		store.descriptors[tag] = ocispec.Descriptor{Digest: digest.FromString(tag)}
	}
	result, err := deleteRepositoryTags(context.Background(), store, tags)
	if err != nil || len(result.DeletedTags) != len(tags) || len(store.deleted) != len(tags) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if store.maxActive < 2 || store.maxActive > repositoryDeleteConcurrency || store.active != 0 {
		t.Fatalf("maxActive=%d active=%d", store.maxActive, store.active)
	}
}
func TestDeleteRepositoryTagsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := &deleteTagStore{}
	result, err := deleteRepositoryTags(ctx, store, []string{"v1"})
	if err != nil || len(result.FailedTags) != 1 || len(store.deleted) != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
func TestDeleteTagsRejectsEmptyOrInvalidSelection(t *testing.T) {
	for _, tags := range [][]string{nil, {}, {""}, {"latest", "sha256:abc"}, {"a/b"}} {
		if _, err := (Repository{}).DeleteTags(context.Background(), nil, tags); err == nil {
			t.Fatalf("accepted selection %v", tags)
		}
	}
}
