package cli

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	pb "github.com/w3ft-net/weft/proto/weftpb"
)

// fleet is a fake coordinator: shards that, once relaunched, report the new
// binary and a fresh heartbeat after a number of polls.
type fleet struct {
	buckets   []*pb.BucketInfo
	shards    map[string]*pb.ShardInfo
	newSHA    string
	relaunch  []string
	failOn    string // a shard whose relaunch errors
	stuck     string // a shard that never comes back
	pollsLeft map[string]int
}

func (f *fleet) AdminBuckets() ([]*pb.BucketInfo, error) { return f.buckets, nil }

func (f *fleet) AdminShards(bucket int64) ([]*pb.ShardInfo, error) {
	var out []*pb.ShardInfo
	for _, s := range f.shards {
		if bucket == 0 || s.BucketId == bucket {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fleet) AdminShard(id string) (*pb.ShardInfo, error) {
	s, ok := f.shards[id]
	if !ok {
		return nil, errors.New("no such shard")
	}
	if n, rolling := f.pollsLeft[id]; rolling && id != f.stuck {
		if n > 0 {
			f.pollsLeft[id]--
		} else {
			s.BinarySha = f.newSHA
			s.LastHeartbeatAt = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
		}
	}
	return s, nil
}

func (f *fleet) AdminRelaunch(id string) error {
	if id == f.failOn {
		return errors.New("refused")
	}
	f.relaunch = append(f.relaunch, id)
	f.pollsLeft[id] = 1
	return nil
}

func (f *fleet) AdminForceRemove(string, bool) error { return nil }

func newFleet() *fleet {
	old := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	mk := func(id string, bucket int64, state, sha string) *pb.ShardInfo {
		return &pb.ShardInfo{Id: id, BucketId: bucket, State: state, BinarySha: sha, LastHeartbeatAt: old}
	}
	return &fleet{
		buckets: []*pb.BucketInfo{{Id: 1, Label: "a"}, {Id: 2, Label: "b"}},
		shards: map[string]*pb.ShardInfo{
			"s1": mk("s1", 1, "INGESTING", "old"),
			"s2": mk("s2", 1, "READ_ONLY", "new"),
			"s3": mk("s3", 2, "INGESTING", ""),
			"s4": mk("s4", 2, "ARCHIVED", "old"),
			"s5": mk("s5", 2, "LAUNCHING", "old"),
		},
		newSHA:    "new",
		pollsLeft: map[string]int{},
	}
}

func fast() rollOpts { return rollOpts{timeout: time.Second, every: time.Millisecond, targetSHA: "new"} }

func TestShardsToRoll_OnlyLiveAndNotAlreadyCurrent(t *testing.T) {
	f := newFleet()
	all, _ := f.AdminShards(0)
	if got, want := shardsToRoll(all, ""), []string{"s1", "s2", "s3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no target: rolled %v, want %v (live ones only)", got, want)
	}
	// s2 is on the target; s3 reports nothing, so it is rolled.
	if got, want := shardsToRoll(all, "new"), []string{"s1", "s3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("target new: rolled %v, want %v", got, want)
	}
}

func TestRollAll_RollsOneAtATimeAndWaitsForTheNewBinary(t *testing.T) {
	f := newFleet()
	if err := rollAll(context.Background(), f, 0, fast()); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(f.relaunch, ","), "s1,s3"; got != want {
		t.Errorf("relaunched %s, want %s", got, want)
	}
}

func TestRollAll_OneBucket(t *testing.T) {
	f := newFleet()
	if err := rollAll(context.Background(), f, 2, fast()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.relaunch, ","); got != "s3" {
		t.Errorf("relaunched %s, want only bucket 2's s3", got)
	}
}

func TestRollAll_StopsAtTheFirstFailureUnlessToldToGoOn(t *testing.T) {
	f := newFleet()
	f.failOn = "s1"
	if err := rollAll(context.Background(), f, 0, fast()); err == nil || len(f.relaunch) != 0 {
		t.Fatalf("a failed relaunch: err=%v relaunched %v, want an error and nothing after it", err, f.relaunch)
	}

	f = newFleet()
	f.failOn = "s1"
	o := fast()
	o.keepGoing = true
	err := rollAll(context.Background(), f, 0, o)
	if err == nil || strings.Join(f.relaunch, ",") != "s3" {
		t.Fatalf("continue-on-failure: err=%v relaunched %v, want an error and s3 rolled", err, f.relaunch)
	}
}

func TestRollShard_TimesOutOnAShardThatNeverReturns(t *testing.T) {
	f := newFleet()
	f.stuck = "s1"
	o := fast()
	o.timeout = 50 * time.Millisecond
	err := rollShard(context.Background(), f, "s1", o)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("a shard that never returns: %v, want a timeout", err)
	}
}

func TestRollShard_AnOldBinaryIsNoSuccessWhenATargetIsSet(t *testing.T) {
	f := newFleet()
	f.newSHA = "old" // it comes back, on the wrong binary
	o := fast()
	o.timeout = 50 * time.Millisecond
	if err := rollShard(context.Background(), f, "s1", o); err == nil {
		t.Fatal("a shard that came back on the old binary counted as rolled")
	}
}
