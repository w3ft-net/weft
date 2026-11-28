package cli

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/w3ft-net/weft/cmd/weft/ui"
	pb "github.com/w3ft-net/weft/proto/weftpb"
)

// adminRemote is what the admin commands ask of the server.
type adminRemote interface {
	AdminBuckets() ([]*pb.BucketInfo, error)
	AdminShards(bucket int64) ([]*pb.ShardInfo, error)
	AdminShard(id string) (*pb.ShardInfo, error)
	AdminRelaunch(id string) error
	AdminForceRemove(id string, force bool) error
}

// liveStates are the shard states that hold data and a binary worth upgrading.
// A LAUNCHING shard is already coming up on the current image; the rest have
// nothing to upgrade.
var liveStates = map[string]bool{"INGESTING": true, "READ_ONLY": true, "DEGRADED": true}

// shardsToRoll is the ids of the live shards, in order, leaving out those whose
// binary already is target. An empty target rolls every live shard. A shard
// that reports no binary is rolled too: it may be on old code.
func shardsToRoll(shards []*pb.ShardInfo, target string) []string {
	var ids []string
	for _, sh := range shards {
		if !liveStates[sh.State] || (target != "" && sh.BinarySha == target) {
			continue
		}
		ids = append(ids, sh.Id)
	}
	sort.Strings(ids)
	return ids
}

// awaitShard waits for the shard to be back in a live state with a heartbeat
// after cutoff, and on wantSHA when that is set. The cutoff matters because the
// row reads with its pre-relaunch heartbeat for a moment; the SHA matters
// because a shard that came back on the old binary is no success.
func awaitShard(ctx context.Context, r adminRemote, id string, cutoff time.Time, wantSHA string, every time.Duration) error {
	for {
		sh, err := r.AdminShard(id)
		if err != nil {
			return fmt.Errorf("poll %s: %w", id, err)
		}
		var hb time.Time
		if sh.LastHeartbeatAt != "" {
			hb, _ = time.Parse(time.RFC3339Nano, sh.LastHeartbeatAt)
		}
		if liveStates[sh.State] && hb.After(cutoff) && (wantSHA == "" || sh.BinarySha == wantSHA) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for %s (state %s, heartbeat %v, binary %q, wanted %q): %w",
				id, sh.State, hb, sh.BinarySha, wantSHA, ctx.Err())
		case <-time.After(every):
		}
	}
}

type rollOpts struct {
	timeout, every time.Duration
	targetSHA      string
	keepGoing      bool
}

// rollShard relaunches one shard and waits for it to serve again.
func rollShard(ctx context.Context, r adminRemote, id string, o rollOpts) error {
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	cutoff := time.Now()
	if err := r.AdminRelaunch(id); err != nil {
		return fmt.Errorf("relaunch %s: %w", id, err)
	}
	fmt.Printf("  relaunch fired for %s; waiting for it to serve again...\n", id)
	if err := awaitShard(ctx, r, id, cutoff, o.targetSHA, o.every); err != nil {
		return err
	}
	fmt.Printf("  %s is back serving\n", id)
	return nil
}

// rollBucket rolls the shards of one bucket, one at a time.
func rollBucket(ctx context.Context, r adminRemote, b *pb.BucketInfo, o rollOpts) error {
	shards, err := r.AdminShards(b.Id)
	if err != nil {
		return fmt.Errorf("list shards of bucket %d: %w", b.Id, err)
	}
	ids := shardsToRoll(shards, o.targetSHA)
	live := 0
	for _, sh := range shards {
		if liveStates[sh.State] {
			live++
		}
	}
	if skipped := live - len(ids); o.targetSHA != "" && skipped > 0 {
		fmt.Printf("bucket %d (%s): %d live, %d already on %s (skipped), %d to roll\n", b.Id, b.Label, live, skipped, o.targetSHA, len(ids))
	} else {
		fmt.Printf("bucket %d (%s): %d live shard(s) to roll\n", b.Id, b.Label, len(ids))
	}
	var failed []string
	for _, id := range ids {
		fmt.Printf("rolling %s...\n", id)
		if err := rollShard(ctx, r, id, o); err != nil {
			if !o.keepGoing {
				return fmt.Errorf("roll %s: %w", id, err)
			}
			ui.Errorf("  FAILED %s: %v (continuing)\n", id, err)
			failed = append(failed, id)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("bucket %d: %d shard(s) failed: %v", b.Id, len(failed), failed)
	}
	return nil
}

// rollAll rolls every bucket, or only bucket when that is not 0.
func rollAll(ctx context.Context, r adminRemote, bucket int64, o rollOpts) error {
	buckets, err := r.AdminBuckets()
	if err != nil {
		return fmt.Errorf("list buckets: %w", err)
	}
	var failed bool
	for _, b := range buckets {
		if bucket != 0 && b.Id != bucket {
			continue
		}
		if err := rollBucket(ctx, r, b, o); err != nil {
			if !o.keepGoing {
				return err
			}
			ui.Errorf("%v (continuing)\n", err)
			failed = true
		}
	}
	if failed {
		return fmt.Errorf("roll finished with failures (see above)")
	}
	return nil
}

func adminCmd(e Env) *cobra.Command {
	cmd := &cobra.Command{Use: "admin", Short: "Operate the shard fleet (shards, buckets, roll, force-remove)"}
	remote := func() (adminRemote, error) { return e.Coordinator() }

	cmd.AddCommand(&cobra.Command{
		Use: "buckets", Short: "List the shard buckets", Args: cobra.NoArgs,
		RunE: runE(func(*cobra.Command, []string) error {
			r, err := remote()
			if err != nil {
				return err
			}
			bs, err := r.AdminBuckets()
			if err != nil {
				return err
			}
			for _, b := range bs {
				fmt.Printf("%d\t%s\ttier=%s\ttarget=%d\t%s\n", b.Id, b.Label, b.Tier, b.TargetIngestingCount, b.State)
			}
			return nil
		}),
	})

	var bucket int64
	shards := &cobra.Command{
		Use: "shards", Short: "List the shards", Args: cobra.NoArgs,
		RunE: runE(func(*cobra.Command, []string) error {
			r, err := remote()
			if err != nil {
				return err
			}
			ss, err := r.AdminShards(bucket)
			if err != nil {
				return err
			}
			for _, s := range ss {
				fmt.Printf("%s\tbucket=%d\t%s\t%s\trows=%d\tbinary=%s\n", s.Id, s.BucketId, s.State, s.WindowStart, s.RowCount, s.BinarySha)
			}
			return nil
		}),
	}
	shards.Flags().Int64Var(&bucket, "bucket", 0, "Only this bucket's shards")
	cmd.AddCommand(shards)

	var o rollOpts
	opts := func(c *cobra.Command) {
		c.Flags().DurationVar(&o.timeout, "per-shard-timeout", 15*time.Minute, "Deadline for each shard to relaunch and serve again")
		c.Flags().DurationVar(&o.every, "poll-interval", 5*time.Second, "How often to check a relaunching shard")
		c.Flags().StringVar(&o.targetSHA, "target-sha", "", "Skip shards already on this binary SHA, and require the relaunched shard to report it")
	}
	roll := &cobra.Command{
		Use: "roll SHARD", Short: "Relaunch one shard onto the current binary", Args: cobra.ExactArgs(1),
		RunE: runE(func(c *cobra.Command, args []string) error {
			r, err := remote()
			if err != nil {
				return err
			}
			return rollShard(c.Context(), r, args[0], o)
		}),
	}
	opts(roll)
	cmd.AddCommand(roll)

	var rollBucketID int64
	rollAllCmd := &cobra.Command{
		Use: "roll-all", Short: "Relaunch every live shard onto the current binary, one at a time", Args: cobra.NoArgs,
		RunE: runE(func(c *cobra.Command, _ []string) error {
			r, err := remote()
			if err != nil {
				return err
			}
			return rollAll(c.Context(), r, rollBucketID, o)
		}),
	}
	opts(rollAllCmd)
	rollAllCmd.Flags().BoolVar(&o.keepGoing, "continue-on-failure", false, "Keep going past a shard that fails")
	rollAllCmd.Flags().Int64Var(&rollBucketID, "bucket", 0, "Only this bucket")
	cmd.AddCommand(rollAllCmd)

	var yes, force bool
	remove := &cobra.Command{
		Use: "force-remove SHARD", Short: "Discard a shard stuck archiving (dry run unless --yes)", Args: cobra.ExactArgs(1),
		RunE: runE(func(_ *cobra.Command, args []string) error {
			r, err := remote()
			if err != nil {
				return err
			}
			sh, err := r.AdminShard(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("shard %s: state=%s instance=%q parquet=%q rows=%d\n", sh.Id, sh.State, sh.InstanceId, sh.ParquetPath, sh.RowCount)
			if !yes {
				ui.Hintln("dry run: re-run with --yes to remove its registry entry and record (S3 data is not touched)")
				return nil
			}
			if err := r.AdminForceRemove(args[0], force); err != nil {
				return err
			}
			ui.Successf("Removed shard: %s\n", args[0])
			return nil
		}),
	}
	remove.Flags().BoolVar(&yes, "yes", false, "Actually remove the shard")
	remove.Flags().BoolVar(&force, "force", false, "Remove even if the shard still records an instance or volume (they are orphaned)")
	cmd.AddCommand(remove)
	return cmd
}
