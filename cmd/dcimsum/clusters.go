package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

// clustersUsage is the usage of the commands for clusters.
const clustersUsage = `Usage:
  dcimsum clusters list [--json]        the clusters, and how their nodes are
  dcimsum clusters nodes [TEXT] [--cluster NAME] [--state down|firing|drained|unknown|ready]
                [--unmatched] [--json]  the nodes, the worst first, with the device each is
  dcimsum clusters add NAME --kind kubernetes --address URL --secret-file FILE [--ca-file FILE]
                [--drain yes|no]
  dcimsum clusters add NAME --kind slurm --device NAME [--drain yes|no]
  dcimsum clusters add NAME --kind prometheus --address URL [--user NAME] [--secret-file FILE]
                [--ca-file FILE] [--label LABEL,...]
                                        add one and read it; --dry-run tries it and adds nothing
  dcimsum clusters set NAME [--name NEW] [--on | --off] [--issues yes|no] and the flags of add
                                        change what is given and leave the rest
  dcimsum clusters read NAME            read one now and say how it went
  dcimsum clusters match NODE (--device NAME | --none | --auto) [--cluster NAME]
                                        say which device a node is, that it is none, or that it is
                                        to be found by its name again
  dcimsum clusters remove NAME [--yes]  delete one, with what it said of its nodes
`

// cluster is the part of a cluster the command line shows and sends back changed.
type cluster struct {
	ID          int64    `json:"id"`
	Version     int64    `json:"version"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Enabled     bool     `json:"enabled"`
	Issues      bool     `json:"issues"`
	Drain       bool     `json:"drain"`
	URL         string   `json:"url"`
	CA          string   `json:"ca"`
	Username    string   `json:"username"`
	Labels      []string `json:"labels"`
	DeviceID    *int64   `json:"device_id"`
	DeviceName  string   `json:"device_name"`
	Description string   `json:"description"`
	Software    string   `json:"software"`
	AnsweredAt  string   `json:"answered_at"`
	Error       string   `json:"error"`
	Detail      string   `json:"detail"`
	Nodes       struct {
		Total     int64 `json:"total"`
		Ready     int64 `json:"ready"`
		Drained   int64 `json:"drained"`
		Down      int64 `json:"down"`
		Unknown   int64 `json:"unknown"`
		Firing    int64 `json:"firing"`
		Unmatched int64 `json:"unmatched"`
	} `json:"nodes"`
}

// clusterIn is a cluster as it is sent: what the server fills in itself is not part of it.
type clusterIn struct {
	ID          int64    `json:"id,omitempty"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Enabled     bool     `json:"enabled"`
	Issues      bool     `json:"issues"`
	Drain       bool     `json:"drain,omitempty"`
	URL         string   `json:"url,omitempty"`
	CA          string   `json:"ca,omitempty"`
	Username    string   `json:"username,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	DeviceID    *int64   `json:"device_id,omitempty"`
	Description string   `json:"description,omitempty"`
	Secret      *string  `json:"secret,omitempty"`
}

// clusterNode is the part of a node the command line shows.
type clusterNode struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Cluster    string `json:"cluster_name"`
	State      string `json:"state"`
	Says       string `json:"says"`
	Since      string `json:"since"`
	Reason     string `json:"reason"`
	SetBy      string `json:"set_by"`
	DeviceName string `json:"device_name"`
	Matched    string `json:"matched"`
	Stale      bool   `json:"stale"`
}

// why is the reason of a node's state with who gave it, or else the cluster's own words for it.
func (n clusterNode) why() string {
	switch {
	case n.Reason != "" && n.SetBy != "":
		return n.Reason + " (" + n.SetBy + ")"
	case n.Reason != "":
		return n.Reason
	case n.State != "ready":
		return n.Says
	}
	return ""
}

// device is what the column for a node's device says.
func (n clusterNode) device() string {
	switch {
	case n.DeviceName != "":
		return n.DeviceName
	case n.Matched == "none":
		return "(not a device)"
	case n.Matched == "many":
		return "(several match)"
	}
	return "(none found)"
}

// clusterNamed is the cluster with a name, in any case, as the server tells them apart.
func (c *apiClient) clusterNamed(name string) (*cluster, error) {
	list, _, err := listOf[cluster](c, "/clusters")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Name, strings.TrimSpace(name)) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("there is no cluster %q (dcimsum clusters list shows them)", name)
}

// clustersCmd lists the clusters and their nodes, and adds, changes, reads and removes clusters.
func clustersCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("clusters", clustersUsage, args, stdout)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dcimsum clusters "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch what {
	case "list":
		return clustersList(newLook("clusters list", stdout, stderr), rest)
	case "nodes":
		return clustersNodes(newLook("clusters nodes", stdout, stderr), rest)
	case "add", "set":
		return clustersPut(fs, what == "add", rest, stdin, stdout)
	case "read":
		c, one, err := clusterOf(fs, rest)
		if err != nil {
			return err
		}
		return c.readCluster(one, stdout)
	case "match":
		return clustersMatch(fs, rest, stdout)
	case "remove":
		yes := fs.Bool("yes", false, "do not ask")
		c, one, err := clusterOf(fs, rest)
		if err != nil {
			return err
		}
		if !*yes {
			fmt.Fprintf(stderr, "Delete the cluster %s, with what it said of %d %s? The devices stay. [y/N] ", visible(one.Name), one.Nodes.Total, plural(int(one.Nodes.Total), "node"))
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if line = strings.TrimSpace(line); err != nil && line == "" {
				fmt.Fprintln(stderr)
				return errors.New("nobody answered, so nothing was done (--yes goes on without asking)")
			}
			if !strings.EqualFold(line, "y") && !strings.EqualFold(line, "yes") {
				return errors.New("nothing was done")
			}
		}
		if _, err := c.ask(http.MethodDelete, "/clusters/"+strconv.FormatInt(one.ID, 10), one.Version, nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s.\n", visible(one.Name))
		return nil
	}
	return fmt.Errorf("clusters has no %q\n\n%s", what, strings.TrimRight(clustersUsage, "\n"))
}

// clusterOf is the server and the one cluster that a command names.
func clusterOf(fs *flag.FlagSet, args []string) (*apiClient, *cluster, error) {
	names, err := parseFlags(fs, args)
	if err != nil {
		return nil, nil, err
	}
	if len(names) != 1 {
		return nil, nil, fmt.Errorf("%s takes the name of one cluster (dcimsum clusters list shows them)", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	c, err := loadClient()
	if err != nil {
		return nil, nil, err
	}
	one, err := c.clusterNamed(names[0])
	return c, one, err
}

// clustersList shows the clusters.
func clustersList(l *look, args []string) error {
	if err := parseOnlyFlags(l.FlagSet, args); err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	list, raw, err := listOf[cluster](c, "/clusters")
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	var rows [][]string
	for _, x := range list {
		on := "yes"
		if !x.Enabled {
			on = "no"
		}
		software := x.Software
		if software == "" {
			software = x.Kind
		}
		row := []string{x.Name, software, on}
		for _, n := range []int64{x.Nodes.Total, x.Nodes.Down, x.Nodes.Firing, x.Nodes.Drained, x.Nodes.Unknown, x.Nodes.Unmatched} {
			row = append(row, strconv.FormatInt(n, 10))
		}
		rows = append(rows, append(row, when(x.AnsweredAt), why(nil, x.Error, x.Detail)))
	}
	if err := l.table([]string{"CLUSTER", "SOFTWARE", "ON", "NODES", "DOWN", "FIRING", "DRAINED", "UNKNOWN", "NO DEVICE", "ANSWERED", "WRONG"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "cluster", "clusters")
	return nil
}

// clustersNodes shows the nodes.
func clustersNodes(l *look, args []string) error {
	in := l.String("cluster", "", "only the nodes of this cluster")
	state := l.String("state", "", "only nodes in this state: down, firing, drained, unknown or ready")
	unmatched := l.Bool("unmatched", false, "only nodes that no device was found for and that nobody said are none")
	text, err := parseFlags(l.FlagSet, args)
	if err != nil {
		return err
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if *in != "" {
		one, err := c.clusterNamed(*in)
		if err != nil {
			return err
		}
		q.Set("cluster", strconv.FormatInt(one.ID, 10))
	}
	if *state != "" {
		q.Set("state", *state)
	}
	if *unmatched {
		q.Set("unmatched", "true")
	}
	if len(text) > 0 {
		q.Set("q", strings.Join(text, " "))
	}
	raw, err := listAll(c, "/cluster-nodes", q)
	if err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(raw)
	}
	list, err := readAs[clusterNode](raw)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, n := range list {
		said := n.State
		if n.Stale {
			// The cluster does not answer, so this is how it was.
			said += " (old)"
		}
		rows = append(rows, []string{n.Name, n.Cluster, said, when(n.Since), n.device(), n.why()})
	}
	if err := l.table([]string{"NODE", "CLUSTER", "STATE", "SINCE", "DEVICE", "WHY"}, rows); err != nil {
		return err
	}
	l.counted(len(list), "node", "nodes")
	return nil
}

// clustersPut adds a cluster or changes one. Only the flags that are given change anything.
func clustersPut(fs *flag.FlagSet, adding bool, args []string, stdin io.Reader, stdout io.Writer) error {
	kind, name, on := new(string), new(string), new(bool)
	if adding {
		kind = fs.String("kind", "", "kubernetes, slurm or prometheus")
	} else {
		name = fs.String("name", "", "another name for it")
		on = fs.Bool("on", false, "read it every minute")
	}
	address := fs.String("address", "", "the address of the Kubernetes API, the Prometheus or the Alertmanager")
	ca := fs.String("ca-file", "", "a file with the certificate of the authority that signed the address's; - is standard input, and an empty name takes it away")
	secret := fs.String("secret-file", "", "a file with the bearer token, or with the password of --user; - is standard input, and an empty name takes it away")
	user := fs.String("user", "", "for prometheus: the user of basic auth")
	label := fs.String("label", "", "for prometheus: the labels of an alert that name the machine, the first one that an alert has; instance without it")
	deviceName := fs.String("device", "", "for slurm: the device whose commands are used, reached over SSH as collection reaches it")
	issues := fs.String("issues", "yes", "yes or no: whether a node that is down, or an alert that fires, is an issue of its device")
	drain := fs.String("drain", "no", "yes or no, for kubernetes and slurm: whether dcimsum may take a device's node out of work before switching the device off, and put it back after")
	off := fs.Bool("off", false, "do not read it every minute")
	text := fs.String("description", "", "a line about it")
	dry := fs.Bool("dry-run", false, "only try it with these settings, and store nothing")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return fmt.Errorf("%s takes one name", strings.TrimPrefix(fs.Name(), "dcimsum "))
	}
	if adding && *kind == "" {
		return errors.New("say what it is: --kind kubernetes, slurm or prometheus")
	}
	if *issues != "yes" && *issues != "no" {
		return fmt.Errorf("--issues is yes or no, not %q", *issues)
	}
	if *drain != "yes" && *drain != "no" {
		return fmt.Errorf("--drain is yes or no, not %q", *drain)
	}
	if *on && *off {
		return errors.New("it is either --on or --off")
	}
	if *ca == "-" && *secret == "-" {
		return errors.New("standard input holds one of the two: give the other as a file")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	in := clusterIn{Name: names[0], Kind: *kind, Enabled: true, Issues: true}
	path, version := "/clusters", int64(0)
	if !adding {
		was, err := c.clusterNamed(names[0])
		if err != nil {
			return err
		}
		path, version = path+"/"+strconv.FormatInt(was.ID, 10), was.Version
		in = clusterIn{ID: was.ID, Name: was.Name, Kind: was.Kind, Enabled: was.Enabled, Issues: was.Issues, Drain: was.Drain, URL: was.URL, CA: was.CA,
			Username: was.Username, Labels: was.Labels, DeviceID: was.DeviceID, Description: was.Description}
	}
	var wrong error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			in.Name = *name
		case "address":
			in.URL = *address
		case "user":
			in.Username = *user
		case "label":
			in.Labels = strings.FieldsFunc(*label, func(r rune) bool { return r == ',' || r == ' ' })
		case "issues":
			in.Issues = *issues == "yes"
		case "drain":
			in.Drain = *drain == "yes"
		case "on":
			in.Enabled = *on
		case "off":
			in.Enabled = !*off
		case "description":
			in.Description = *text
		case "ca-file":
			in.CA, err = fileText(*ca, stdin)
			wrong = errors.Join(wrong, err)
		case "secret-file":
			s, err := fileText(*secret, stdin)
			in.Secret, wrong = &s, errors.Join(wrong, err)
		case "device":
			id, err := findDevice(c, *deviceName)
			in.DeviceID, wrong = &id, errors.Join(wrong, err)
		}
	})
	if wrong != nil {
		return wrong
	}
	if *dry {
		return c.tryCluster(in, stdout)
	}
	in.ID = 0
	method, did := http.MethodPost, "Added"
	if !adding {
		method, did = http.MethodPut, "Changed"
	}
	var got cluster
	if _, err := c.ask(method, path, version, in, &got); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s.\n", did, visible(got.Name))
	if !got.Enabled {
		return nil
	}
	// Whether it can be read is what one wants to know next. A server that reads none has said nothing
	// wrong of the change.
	err = c.readCluster(&got, stdout)
	var refused *apiError
	if errors.As(err, &refused) && refused.Status == http.StatusConflict {
		return nil
	}
	return err
}

// fileText is the text of a file, or of standard input for "-", without the line ending that an
// editor leaves after a token. No name is no text.
func fileText(name string, stdin io.Reader) (string, error) {
	switch name {
	case "":
		return "", nil
	case "-":
		b, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		return strings.TrimSpace(string(b)), err
	}
	b, err := os.ReadFile(name)
	return strings.TrimSpace(string(b)), err
}

// tryCluster reads a cluster with settings that are not stored, and says how it went.
func (c *apiClient) tryCluster(in clusterIn, stdout io.Writer) error {
	var got struct {
		OK       bool   `json:"ok"`
		Software string `json:"software"`
		Nodes    int64  `json:"nodes"`
		Matched  int64  `json:"matched"`
		Error    string `json:"error"`
		Detail   string `json:"detail"`
	}
	if _, err := c.do(http.MethodPost, "/clusters/test", in, &got); err != nil {
		return err
	}
	if !got.OK {
		// A failure is one for scripts too: the command ends with 1.
		return fmt.Errorf("it could not be read: %s", visible(why(nil, got.Error, got.Detail)))
	}
	fmt.Fprintf(stdout, "%s: %s, %d found among the devices. Nothing was stored.\n", visible(got.Software), nodesOf(in.Kind, got.Nodes), got.Matched)
	return nil
}

// nodesOf counts what a kind of cluster has: a Prometheus names only the machines alerts fire for.
func nodesOf(kind string, n int64) string {
	if kind == "prometheus" {
		return fmt.Sprintf("alerts fire for %d %s", n, plural(int(n), "machine"))
	}
	return fmt.Sprintf("%d %s", n, plural(int(n), "node"))
}

// readCluster reads a stored cluster now and says how it went.
func (c *apiClient) readCluster(one *cluster, stdout io.Writer) error {
	var got cluster
	if _, err := c.do(http.MethodPost, "/clusters/"+strconv.FormatInt(one.ID, 10)+"/read", nil, &got); err != nil {
		return err
	}
	if got.Error != "" {
		return fmt.Errorf("%s could not be read: %s", visible(got.Name), visible(why(nil, got.Error, got.Detail)))
	}
	fmt.Fprintf(stdout, "%s: %s", visible(got.Software), nodesOf(got.Kind, got.Nodes.Total))
	for _, s := range []struct {
		n    int64
		word string
	}{{got.Nodes.Down, "down"}, {got.Nodes.Drained, "drained"}, {got.Nodes.Unknown, "unknown"}, {got.Nodes.Unmatched, "with no device"}} {
		if s.n > 0 {
			fmt.Fprintf(stdout, ", %d %s", s.n, s.word)
		}
	}
	fmt.Fprintln(stdout, ".")
	return nil
}

// clustersMatch says which device a node is.
func clustersMatch(fs *flag.FlagSet, args []string, stdout io.Writer) error {
	deviceName := fs.String("device", "", "the device it is")
	none := fs.Bool("none", false, "it is no device here, such as a virtual machine")
	auto := fs.Bool("auto", false, "take back what was said and find it by its name and address")
	in := fs.String("cluster", "", "the cluster it is a node of, where more than one has a node of this name")
	names, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	given := 0
	for _, yes := range []bool{*deviceName != "", *none, *auto} {
		if yes {
			given++
		}
	}
	if len(names) != 1 || given != 1 {
		return errors.New("clusters match takes the name of one node and one of --device NAME, --none and --auto")
	}
	c, err := loadClient()
	if err != nil {
		return err
	}
	q := url.Values{"q": {names[0]}}
	if *in != "" {
		one, err := c.clusterNamed(*in)
		if err != nil {
			return err
		}
		q.Set("cluster", strconv.FormatInt(one.ID, 10))
	}
	raw, err := listAll(c, "/cluster-nodes", q)
	if err != nil {
		return err
	}
	list, err := readAs[clusterNode](raw)
	if err != nil {
		return err
	}
	// The search finds more than names, and a part of one.
	list = slices.DeleteFunc(list, func(n clusterNode) bool { return !strings.EqualFold(n.Name, names[0]) })
	switch len(list) {
	case 0:
		return fmt.Errorf("there is no node %q (dcimsum clusters nodes shows them)", names[0])
	case 1:
	default:
		of := make([]string, len(list))
		for i, n := range list {
			of[i] = n.Cluster
		}
		return fmt.Errorf("there is a node %q in %s: name one with --cluster", names[0], strings.Join(of, " and "))
	}
	body := map[string]any{}
	if *deviceName != "" {
		id, err := findDevice(c, *deviceName)
		if err != nil {
			return err
		}
		body["device_id"] = id
	}
	if *none {
		body["none"] = true
	}
	var got clusterNode
	if _, err := c.do(http.MethodPut, "/cluster-nodes/"+strconv.FormatInt(list[0].ID, 10)+"/device", body, &got); err != nil {
		return err
	}
	switch {
	case got.DeviceName != "":
		fmt.Fprintf(stdout, "%s of %s is %s.\n", visible(got.Name), visible(got.Cluster), visible(got.DeviceName))
	case got.Matched == "none":
		fmt.Fprintf(stdout, "%s of %s is not a device.\n", visible(got.Name), visible(got.Cluster))
	default:
		fmt.Fprintf(stdout, "No device was found for %s of %s.\n", visible(got.Name), visible(got.Cluster))
	}
	return nil
}
