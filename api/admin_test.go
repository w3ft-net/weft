package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/w3ft-net/weft/identity"
	pb "github.com/w3ft-net/weft/proto/weftpb"
)

// fakeAdmin is the coordinator's operator surface, recording what it was asked.
type fakeAdmin struct {
	pb.WeftAdminClient
	relaunched, removed []string
	force               bool
	listed              int64
}

func (f *fakeAdmin) ListBuckets(context.Context, *pb.ListBucketsRequest, ...grpc.CallOption) (*pb.ListBucketsResponse, error) {
	return &pb.ListBucketsResponse{Buckets: []*pb.BucketInfo{{Id: 2, Label: "default", Tier: "small", TargetIngestingCount: 1, State: "STASIS"}}}, nil
}

func (f *fakeAdmin) ListShards(_ context.Context, in *pb.ListShardsRequest, _ ...grpc.CallOption) (*pb.ListShardsResponse, error) {
	f.listed = in.BucketId
	return &pb.ListShardsResponse{Shards: []*pb.ShardInfo{{Id: "s1", State: "INGESTING", BinarySha: "abc"}}}, nil
}

func (f *fakeAdmin) GetShard(_ context.Context, in *pb.GetShardRequest, _ ...grpc.CallOption) (*pb.GetShardResponse, error) {
	if in.ShardId == "missing" {
		return nil, status.Error(codes.NotFound, "no such shard")
	}
	return &pb.GetShardResponse{Shard: &pb.ShardInfo{Id: in.ShardId, State: "INGESTING"}}, nil
}

func (f *fakeAdmin) RelaunchShard(_ context.Context, in *pb.RelaunchShardRequest, _ ...grpc.CallOption) (*pb.RelaunchShardResponse, error) {
	f.relaunched = append(f.relaunched, in.ShardId)
	return &pb.RelaunchShardResponse{}, nil
}

func (f *fakeAdmin) ForceRemoveShard(_ context.Context, in *pb.ForceRemoveShardRequest, _ ...grpc.CallOption) (*pb.ForceRemoveShardResponse, error) {
	f.removed, f.force = append(f.removed, in.ShardId), in.Force
	return &pb.ForceRemoveShardResponse{}, nil
}

func adminAPI(t *testing.T) (*openAPI, *fakeAdmin) {
	t.Helper()
	a := newOpenAPI(t)
	f := &fakeAdmin{}
	a.srv.SetAdmin(f)
	a.h = a.srv.Handler()
	return a, f
}

func TestAdmin_NotServedWithoutAnAdminClient(t *testing.T) {
	a := newOpenAPI(t)
	if w := a.do("GET", "/api/admin/buckets", nil); w.Code != http.StatusNotFound {
		t.Fatalf("GET /api/admin/buckets with no admin client = %d, want 404", w.Code)
	}
}

func TestAdmin_ReadsAndActs(t *testing.T) {
	a, f := adminAPI(t)

	w := a.do("GET", "/api/admin/buckets", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"label":"default"`) {
		t.Fatalf("buckets = %d %s", w.Code, w.Body)
	}
	if w = a.do("GET", "/api/admin/shards?bucket=2", nil); w.Code != 200 || f.listed != 2 || !strings.Contains(w.Body.String(), `"binarySha":"abc"`) {
		t.Fatalf("shards = %d %s (bucket %d)", w.Code, w.Body, f.listed)
	}
	if w = a.do("GET", "/api/admin/shards?bucket=x", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("a bucket that is not a number = %d, want 400", w.Code)
	}
	if w = a.do("GET", "/api/admin/shards/s1", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"s1"`) {
		t.Fatalf("shard = %d %s", w.Code, w.Body)
	}
	if w = a.do("GET", "/api/admin/shards/missing", nil); w.Code != http.StatusNotFound {
		t.Fatalf("a missing shard = %d, want 404", w.Code)
	}
	if w = a.do("POST", "/api/admin/shards/s1/relaunch", nil); w.Code != 200 || len(f.relaunched) != 1 || f.relaunched[0] != "s1" {
		t.Fatalf("relaunch = %d, relaunched %v", w.Code, f.relaunched)
	}
	if w = a.do("DELETE", "/api/admin/shards/s9?force=true", nil); w.Code != 200 || len(f.removed) != 1 || !f.force {
		t.Fatalf("force-remove = %d, removed %v force=%v", w.Code, f.removed, f.force)
	}
}

func TestAdmin_NeedsAnAuthenticatedOperator(t *testing.T) {
	a, f := adminAPI(t)
	req, _ := http.NewRequest("POST", "/api/admin/shards/s1/relaunch", nil)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || len(f.relaunched) != 0 {
		t.Fatalf("an unauthenticated relaunch = %d, relaunched %v", w.Code, f.relaunched)
	}

	// An authenticated caller the authorizer does not let operate is refused.
	a.srv.SetAccess(identity.Access{
		PrincipalOf: a.srv.access.PrincipalOf, Scope: a.srv.access.Scope, Authz: denyAll{},
	})
	a.h = a.srv.Handler()
	if w := a.do("POST", "/api/admin/shards/s1/relaunch", nil); w.Code != http.StatusForbidden || len(f.relaunched) != 0 {
		t.Fatalf("a caller who may not operate = %d, relaunched %v", w.Code, f.relaunched)
	}
}

type denyAll struct{}

func (denyAll) Authorize(context.Context, identity.Principal, identity.Action, identity.Resource) error {
	return identity.Denied("no")
}
