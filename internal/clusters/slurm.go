package clusters

import (
	"bytes"
	"context"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Slurm: what scontrol says of the nodes, on a machine of the cluster that has the command, and on
// which nodes squeue says jobs run. Their text is read and not their JSON, which older versions do
// not have and whose form changes with each version of its API. Nothing else is run, and nothing as
// another user.

// slurmEnv finds Slurm's commands and has them write times in UTC and in the usual form, whatever
// the machine or the account has set. A program may be where only a login shell finds it.
const slurmEnv = `mark=dcimsum-slurm
PATH="$PATH:/usr/local/bin:/usr/bin:/bin:/opt/slurm/bin:/usr/local/slurm/bin:/opt/slurm/current/bin:/cm/shared/apps/slurm/current/bin"
command -v scontrol >/dev/null 2>&1 || . /etc/profile >/dev/null 2>&1 || :
LC_ALL=C TZ=UTC0 SLURM_TIME_FORMAT=standard
export PATH LC_ALL TZ SLURM_TIME_FORMAT
echo "$mark begin"
command -v scontrol >/dev/null 2>&1 || { echo "$mark none"; exit 0; }
`

// slurmScript prints the version and the nodes, and then the nodes of each job that holds some, each
// after a line that starts with the mark. A job that runs on several nodes is one line with all of
// them. That the jobs could not be listed costs their count and nothing else.
const slurmScript = slurmEnv + `scontrol --version 2>&1
echo "$mark nodes"
scontrol --all --oneliner show nodes 2>&1
echo "$mark end $?"
echo "$mark jobs"
squeue --noheader --all --states=RUNNING,SUSPENDED,COMPLETING --format=%N 2>/dev/null
echo "$mark jobs end $?"
`

// maxJobNodes is the most nodes of all the jobs together that are counted: a cluster of 20,000 nodes
// with a job on each of their cores. Past it no node has a count.
const maxJobNodes = 5_000_000

// slurm reads the nodes of a Slurm.
func slurm(ctx context.Context, src *Source) (*model.ClusterReading, error) {
	if src.Fields.DeviceID == nil || src.Run == nil {
		return nil, collect.Errorf(collect.NotConfigured, "the cluster has no device to ask it on")
	}
	raw, err := src.Run(ctx, slurmScript)
	if err != nil {
		return nil, err
	}
	return parseSlurm(raw, src.Now)
}

// parseSlurm reads what slurmScript printed.
func parseSlurm(raw []byte, now time.Time) (*model.ClusterReading, error) {
	// What a login script prints comes before the first mark.
	_, raw, ok := bytes.Cut(raw, []byte("dcimsum-slurm begin\n"))
	if !ok {
		return nil, collect.Errorf(collect.Protocol, "the machine did not run the command: %s", short(string(raw), maxText))
	}
	if bytes.HasPrefix(raw, []byte("dcimsum-slurm none")) {
		return nil, collect.Errorf(collect.NotConfigured, "the machine has no scontrol: choose one that Slurm's commands are installed on")
	}
	head, rest, _ := bytes.Cut(raw, []byte("dcimsum-slurm nodes\n"))
	nodes, tail, ended := bytes.Cut(rest, []byte("dcimsum-slurm end "))
	if !ended {
		return nil, collect.Errorf(collect.Protocol, "the answer ended before its end")
	}
	// The version is slurm 24.11.5 or, as Debian has it, slurm-wlm 24.11.5.
	out := &model.ClusterReading{Software: "Slurm"}
	if f := strings.Fields(string(head)); len(f) == 2 && strings.HasPrefix(f[0], "slurm") {
		out.Software = "Slurm " + f[1]
	}
	status, jobs, _ := bytes.Cut(tail, []byte("\n"))
	if status := strings.TrimSpace(string(status)); status != "0" {
		says := short(string(nodes), maxText)
		switch {
		case strings.Contains(says, "denied"):
			return nil, collect.Errorf(collect.Permission, "scontrol: %s", says)
		// The machine is not one of the cluster's.
		case strings.Contains(says, "Could not establish a configuration source"), strings.Contains(says, "Unable to process configuration"):
			return nil, collect.Errorf(collect.NotConfigured, "the machine has no settings of a Slurm cluster: %s", says)
		// The controller is down, or leaves what it is asked unanswered.
		case strings.Contains(says, "slurm_load_node error"), strings.Contains(says, "Unable to contact slurm controller"):
			return nil, collect.Errorf(collect.Unreachable, "scontrol: %s", says)
		}
		return nil, collect.Errorf(collect.Protocol, "scontrol ended with %s: %s", short(status, 20), says)
	}
	for line := range bytes.Lines(nodes) {
		if n, ok := slurmNode(string(bytes.TrimSpace(line))); ok {
			if n.Since > model.Millis(now.UnixMilli()) {
				n.Since = 0
			}
			out.Nodes = append(out.Nodes, n)
		}
		if len(out.Nodes) > maxNodes {
			return nil, tooLarge("more than " + strconv.Itoa(maxNodes) + " nodes")
		}
	}
	if counts := slurmJobs(jobs); counts != nil {
		for i := range out.Nodes {
			n := counts[out.Nodes[i].Name]
			out.Nodes[i].About.Jobs = &n
		}
	}
	return out, nil
}

// slurmJobs counts the jobs on each node from what squeue printed after the nodes: nil when it did
// not run, or said more than is counted.
func slurmJobs(raw []byte) map[string]int64 {
	list, tail, ok := bytes.Cut(raw, []byte("dcimsum-slurm jobs end "))
	if !ok || strings.TrimSpace(string(tail)) != "0" {
		return nil
	}
	_, list, ok = bytes.Cut(list, []byte("dcimsum-slurm jobs\n"))
	if !ok {
		return nil
	}
	out, seen := map[string]int64{}, 0
	for line := range bytes.Lines(list) {
		hosts := strings.TrimSpace(string(line))
		// A job that holds no node has none to say.
		if hosts == "" || hosts == "(null)" {
			continue
		}
		names, ok := expandHosts(hosts, maxJobNodes-seen)
		if !ok {
			return nil
		}
		seen += len(names)
		for _, n := range names {
			out[n]++
		}
	}
	return out
}

// slurmKeys are the names that start a value in a line of scontrol show nodes -o, as far as they
// follow one that can have spaces: OS, Reason, Comment and Extra. A word with = in such a text is
// part of the text unless it is one of these.
var slurmKeys = regexp.MustCompile(`(?:^| )(NodeName|Arch|CoresPerSocket|CPUAlloc|CPUEfctv|CPUTot|CPULoad|AvailableFeatures|ActiveFeatures|Gres|GresDrain|GresUsed|NodeAddr|NodeHostName|Port|Version|OS|RealMemory|AllocMem|FreeMem|Sockets|Boards|State|ThreadsPerCore|TmpDisk|Weight|Owner|MCS_label|Partitions|BootTime|SlurmdStartTime|LastBusyTime|ResumeAfterTime|CfgTRES|AllocTRES|CapWatts|CurrentWatts|AveWatts|Reason|Comment|Extra|ExtSensorsJoules|InstanceId|InstanceType|ReservationName|Topology|CertFlags)=`)

// slurmReason is the end of a reason: who gave it and when.
var slurmReason = regexp.MustCompile(`^(.*?) ?\[([^\[\]@]+)@(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d|[^\[\]]*)\]$`)

// slurmValues are the values of one line of scontrol show nodes -o by name; nil for a line that
// does not begin with a name, which is no node.
func slurmValues(line string) map[string]string {
	at := slurmKeys.FindAllStringSubmatchIndex(line, -1)
	if len(at) == 0 || at[0][0] != 0 {
		return nil
	}
	v := map[string]string{}
	for i, m := range at {
		end := len(line)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		// The first of a name counts: the later one would be out of a text.
		if k := line[m[2]:m[3]]; v[k] == "" {
			v[k] = strings.TrimSpace(line[m[1]:end])
		}
	}
	return v
}

// slurmNode reads one line of scontrol show nodes -o. ok is false for one that is no node.
func slurmNode(line string) (model.NodeFields, bool) {
	v := slurmValues(line)
	name := v["NodeName"]
	if name == "" {
		return model.NodeFields{}, false
	}
	n := model.NodeFields{Name: name, Addresses: model.Tags{}}
	if h := v["NodeHostName"]; h != name {
		n.Hostname = h
	}
	// The address is a name where nobody gave another.
	if ip, err := netip.ParseAddr(v["NodeAddr"]); err == nil {
		n.Addresses = model.Tags{ip.Unmap().String()}
	} else if a := v["NodeAddr"]; a != "" && a != name && n.Hostname == "" {
		n.Hostname = a
	}
	n.Says = v["State"]
	n.State, n.About.Drained = slurmState(n.Says)
	if r := v["Reason"]; r != "" {
		n.Reason = r
		if m := slurmReason.FindStringSubmatch(r); m != nil {
			n.Reason, n.SetBy = m[1], m[2]
			// Without a zone: the script has the machine print UTC.
			if t, err := time.Parse("2006-01-02T15:04:05", m[3]); err == nil && n.State != model.NodeReady {
				n.Since = model.Millis(t.UnixMilli())
			}
		}
	}
	// A drain that dcimsum gave has a reason that begins with its name.
	n.About.Ours = n.About.Drained && strings.HasPrefix(n.Reason, drainMark)
	n.About.Version = v["Version"]
	if p := v["Partitions"]; p != "" {
		n.About.Partitions = strings.Split(p, ",")
	}
	if g := v["Gres"]; g != "(null)" {
		n.About.GRES = g
	}
	n.About.CPUs, _ = strconv.ParseInt(v["CPUTot"], 10, 64)
	n.About.CPUsUsed, _ = strconv.ParseInt(v["CPUAlloc"], 10, 64)
	return n, true
}

// slurmState makes one state of Slurm's, which is a word with flags after it, as IDLE+DRAIN or
// DOWN+NOT_RESPONDING; older versions have a * after the word for a node that does not respond.
// drained is whether someone set it aside, also when it is down besides.
func slurmState(says string) (state string, drained bool) {
	parts := strings.Split(strings.ToUpper(says), "+")
	base, silent := strings.CutSuffix(parts[0], "*")
	has := func(flags ...string) bool {
		return slices.ContainsFunc(parts[1:], func(p string) bool { return slices.Contains(flags, strings.TrimSuffix(p, "*")) })
	}
	// MAINTENANCE is a reservation for it, FAIL what an admin sets on one that is about to.
	drained = has("DRAIN", "DRAINING", "DRAINED", "MAINTENANCE", "MAINT", "FAIL", "FAILING") || strings.HasPrefix(base, "DRAIN") || base == "MAINT" || strings.HasPrefix(base, "FAIL")
	switch {
	// Slurm gave it up, also where it turned it off after that or tried to turn it on and waited in vain.
	case base == "DOWN", base == "ERROR":
		return model.NodeDown, drained
	// One that power saving turned off or is turning on does not answer, and is as it should be.
	case has("POWERED_DOWN", "POWERING_DOWN", "POWERING_UP", "POWER_DOWN", "POWER_UP", "POWERED DOWN"):
		state = model.NodeReady
	case base == "NO_RESPOND", silent, has("NOT_RESPONDING", "NO_RESPOND", "INVALID_REG"):
		return model.NodeDown, drained
	case base == "UNKNOWN", base == "FUTURE", base == "INVAL", base == "":
		state = model.NodeUnknown
	default:
		state = model.NodeReady
	}
	if drained {
		state = model.NodeDrained
	}
	return state, drained
}
