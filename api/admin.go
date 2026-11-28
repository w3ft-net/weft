package api

import (
	"net/http"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/w3ft-net/weft/identity"
	pb "github.com/w3ft-net/weft/proto/weftpb"
)

// SetAdmin is the coordinator's operator surface (WeftAdmin), which the
// /api/admin routes forward to. Without it the routes are not served. The
// client must carry the admin credential itself: the api only decides who may
// ask.
func (s *Server) SetAdmin(c pb.WeftAdminClient) { s.admin = c }

// mountAdmin serves the operator routes: reading the shard fleet, relaunching
// a shard onto the current binary, and discarding one stuck archiving. Every
// one needs identity.ActionOperate.
func (s *Server) mountAdmin(mux *http.ServeMux, protected func(http.HandlerFunc) http.Handler) {
	if s.admin == nil {
		return
	}
	mux.Handle("GET /api/admin/buckets", protected(s.handleAdminBuckets))
	mux.Handle("GET /api/admin/shards", protected(s.handleAdminShards))
	mux.Handle("GET /api/admin/shards/{id}", protected(s.handleAdminShard))
	mux.Handle("POST /api/admin/shards/{id}/relaunch", protected(s.handleAdminRelaunch))
	mux.Handle("DELETE /api/admin/shards/{id}", protected(s.handleAdminForceRemove))
}

// operator is false, having answered the request, unless the caller may run
// operator actions.
func (s *Server) operator(w http.ResponseWriter, r *http.Request) bool {
	if s.authorize(r.Context(), GetSession(r), identity.ActionOperate, identity.Resource{}) != nil {
		http.Error(w, "forbidden: operator only", http.StatusForbidden)
		return false
	}
	return true
}

func writeProto(w http.ResponseWriter, m proto.Message) {
	b, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(m)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// adminError answers with the HTTP status the coordinator's gRPC code means.
func adminError(w http.ResponseWriter, err error) {
	st, _ := status.FromError(err)
	code := http.StatusBadGateway
	switch st.Code() {
	case codes.NotFound:
		code = http.StatusNotFound
	case codes.InvalidArgument:
		code = http.StatusBadRequest
	case codes.FailedPrecondition, codes.AlreadyExists:
		code = http.StatusConflict
	case codes.PermissionDenied, codes.Unauthenticated:
		code = http.StatusBadGateway // the api's own admin credential is wrong, not the caller's
	}
	http.Error(w, st.Message(), code)
}

func (s *Server) handleAdminBuckets(w http.ResponseWriter, r *http.Request) {
	if !s.operator(w, r) {
		return
	}
	resp, err := s.admin.ListBuckets(r.Context(), &pb.ListBucketsRequest{})
	if err != nil {
		adminError(w, err)
		return
	}
	writeProto(w, resp)
}

func (s *Server) handleAdminShards(w http.ResponseWriter, r *http.Request) {
	if !s.operator(w, r) {
		return
	}
	var bucket int64
	if v := r.URL.Query().Get("bucket"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.Error(w, "bucket must be a number", http.StatusBadRequest)
			return
		}
		bucket = n
	}
	resp, err := s.admin.ListShards(r.Context(), &pb.ListShardsRequest{BucketId: bucket})
	if err != nil {
		adminError(w, err)
		return
	}
	writeProto(w, resp)
}

func (s *Server) handleAdminShard(w http.ResponseWriter, r *http.Request) {
	if !s.operator(w, r) {
		return
	}
	resp, err := s.admin.GetShard(r.Context(), &pb.GetShardRequest{ShardId: r.PathValue("id")})
	if err != nil {
		adminError(w, err)
		return
	}
	writeProto(w, resp)
}

func (s *Server) handleAdminRelaunch(w http.ResponseWriter, r *http.Request) {
	if !s.operator(w, r) {
		return
	}
	resp, err := s.admin.RelaunchShard(r.Context(), &pb.RelaunchShardRequest{ShardId: r.PathValue("id")})
	if err != nil {
		adminError(w, err)
		return
	}
	writeProto(w, resp)
}

func (s *Server) handleAdminForceRemove(w http.ResponseWriter, r *http.Request) {
	if !s.operator(w, r) {
		return
	}
	resp, err := s.admin.ForceRemoveShard(r.Context(), &pb.ForceRemoveShardRequest{
		ShardId: r.PathValue("id"), Force: r.URL.Query().Get("force") == "true",
	})
	if err != nil {
		adminError(w, err)
		return
	}
	writeProto(w, resp)
}
