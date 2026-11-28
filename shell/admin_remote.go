package shell

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/w3ft-net/weft/proto/weftpb"
)

// adminCall issues one /api/admin request and decodes a protojson answer into
// out, which may be nil.
func (h *HTTPCoordinator) adminCall(method, path string, out proto.Message) error {
	req, err := http.NewRequest(method, h.baseURL+path, nil)
	if err != nil {
		return err
	}
	h.setAuthHeaders(req)
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return httpError(resp)
	}
	if out == nil {
		return nil
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(b, out)
}

// AdminBuckets is every shard bucket.
func (h *HTTPCoordinator) AdminBuckets() ([]*pb.BucketInfo, error) {
	var out pb.ListBucketsResponse
	if err := h.adminCall("GET", "/api/admin/buckets", &out); err != nil {
		return nil, err
	}
	return out.Buckets, nil
}

// AdminShards is the shards of one bucket, or of every bucket when bucket is 0.
func (h *HTTPCoordinator) AdminShards(bucket int64) ([]*pb.ShardInfo, error) {
	path := "/api/admin/shards"
	if bucket != 0 {
		path += "?bucket=" + strconv.FormatInt(bucket, 10)
	}
	var out pb.ListShardsResponse
	if err := h.adminCall("GET", path, &out); err != nil {
		return nil, err
	}
	return out.Shards, nil
}

// AdminShard is one shard's row.
func (h *HTTPCoordinator) AdminShard(id string) (*pb.ShardInfo, error) {
	var out pb.GetShardResponse
	if err := h.adminCall("GET", "/api/admin/shards/"+url.PathEscape(id), &out); err != nil {
		return nil, err
	}
	return out.Shard, nil
}

// AdminRelaunch fires a shard's relaunch onto the current binary and returns
// at once; AdminShard says when it is back.
func (h *HTTPCoordinator) AdminRelaunch(id string) error {
	return h.adminCall("POST", "/api/admin/shards/"+url.PathEscape(id)+"/relaunch", nil)
}

// AdminForceRemove discards a shard stuck archiving. Without force the
// coordinator refuses one that still records an instance or volume.
func (h *HTTPCoordinator) AdminForceRemove(id string, force bool) error {
	path := "/api/admin/shards/" + url.PathEscape(id)
	if force {
		path += "?force=true"
	}
	if err := h.adminCall("DELETE", path, nil); err != nil {
		return fmt.Errorf("force-remove %s: %w", id, err)
	}
	return nil
}
