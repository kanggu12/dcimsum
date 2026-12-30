package masking

import "strings"

// Commands: a table of cron, a script and the list of what runs have passwords in them that no word announces. What -p
// is depends on the program: a port of ssh, a folder for mkdir, and the password for mysql.

// option is one way in which a program is given a secret.
type option struct {
	name string
	// glued is a value that stands in the same word, as in -pSECRET, and apart one in the next.
	glued, apart bool
	// behind is the sign that parts a user from the password, as in -u name:SECRET. Without one all of it is secret.
	behind byte
}

// programs are those that take one on their command line, by name.
var programs = func() map[string][]option {
	all := map[string][]option{}
	for _, l := range []struct {
		names string
		takes []option
	}{
		// With a space behind -p they ask for the password, and what follows is the database.
		{"mysql mysqldump mysqladmin mysqlcheck mysqlimport mysqlshow mariadb mariadb-dump mariadb-admin mariabackup xtrabackup innobackupex", []option{{name: "-p", glued: true}}},
		{"sshpass", []option{{name: "-p", glued: true, apart: true}}},
		{"ipmitool", []option{{name: "-P", glued: true, apart: true}, {name: "-k", apart: true}, {name: "-y", apart: true}}},
		{"ipmipower ipmiconsole racadm ilorest mongo mongosh mongodump mongorestore", []option{{name: "-p", glued: true, apart: true}}},
		{"curl", []option{{name: "-u", glued: true, apart: true, behind: ':'}, {name: "--user", apart: true, behind: ':'}, {name: "-U", glued: true, apart: true, behind: ':'}, {name: "--proxy-user", apart: true, behind: ':'}}},
		{"snmpwalk snmpget snmpgetnext snmpbulkget snmpbulkwalk snmpset snmptable snmpstatus snmptrap snmpinform", []option{{name: "-c", glued: true, apart: true}, {name: "-A", apart: true}, {name: "-X", apart: true}}},
		{"redis-cli", []option{{name: "-a", apart: true}}},
		{"ldapsearch ldapadd ldapmodify ldapdelete ldapwhoami ldappasswd", []option{{name: "-w", glued: true, apart: true}}},
		{"smbclient rpcclient", []option{{name: "-U", glued: true, apart: true, behind: '%'}}},
		{"7z 7za 7zr", []option{{name: "-p", glued: true}}},
		{"unzip zip mosquitto_pub mosquitto_sub sqlcmd", []option{{name: "-P", glued: true, apart: true}}},
		// Of docker only what signs in: -p is a port of a container else.
		{"docker podman", nil},
	} {
		for _, n := range strings.Fields(l.names) {
			all[n] = l.takes
		}
	}
	return all
}()

// signIn is what docker login takes.
var signIn = []option{{name: "-p", glued: true, apart: true}}

// command reads one line from the name of a program on, and says where it ended.
func (m *masker) command(at int) int {
	var takes []option
	program := ""
	// next is the option whose value the next word is.
	var next *option
	for at < len(m.text) {
		m.tick()
		w, end := m.argument(at)
		if w.to == w.from && end {
			return max(w.to, at+1)
		}
		was := m.at(w)
		switch {
		case next != nil:
			m.given(w, *next)
			next = nil
		case was == "|" || was == "||" || was == "&&" || was == "&" || was == ";":
			program, takes = "", nil
		case program == "docker" && was == "login":
			takes = signIn
		case !strings.HasPrefix(was, "-"):
			name := strings.ToLower(was[strings.LastIndexByte(was, '/')+1:])
			if name == "ssh" || name == "scp" || name == "sftp" || name == "rsync" {
				// What sshpass starts: -p is a port from here on.
				program, takes = "", nil
			}
			if t, ok := programs[name]; ok {
				if program, takes = name, t; name == "podman" {
					program = "docker"
				}
			}
		default:
			for i := range takes {
				o := &takes[i]
				if was == o.name && o.apart {
					next = o
				} else if o.glued && strings.HasPrefix(was, o.name) && len(o.name) == 2 && len(was) > 2 {
					m.given(span{w.from + 2, w.to}, *o)
				}
			}
		}
		at = w.to
		if end {
			return at
		}
	}
	return at
}

// given claims what an option was given.
func (m *masker) given(s span, o option) {
	for s.to-s.from > 1 && (m.text[s.from] == '\'' || m.text[s.from] == '"') && m.text[s.to-1] == m.text[s.from] {
		s.from, s.to = s.from+1, s.to-1
	}
	if o.behind != 0 {
		i := strings.IndexByte(m.at(s), o.behind)
		if i < 0 {
			return
		}
		m.maybePerson(span{s.from, s.from + i})
		s.from += i + 1
	}
	m.secret(s)
}

// argument is the next word of a command from a place on, with the quotation marks around it. end is whether the
// command ends behind it: with the line, or with the text of a document that it is in.
func (m *masker) argument(at int) (w span, end bool) {
	t := m.text
	for at < len(t) && (t[at] == ' ' || t[at] == '\t') {
		at++
	}
	w = span{at, at}
	quote := byte(0)
	for ; w.to < len(t); w.to++ {
		c := t[w.to]
		switch {
		case c == '\n':
			return w, true
		case c == '\\' && w.to+1 < len(t) && t[w.to+1] == 'n' && quote == 0:
			// The end of a line in a string of JSON.
			return w, true
		case c == '\\' && quote == 0:
			w.to = min(w.to+1, len(t)-1)
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == ' ' || c == '\t':
			return w, false
		case c == '\'', c == '"' && (w.to == w.from || w.to == w.from+2 && t[w.from] == '-'):
			quote = c
		case c == '"':
			// The end of the string that the command is in.
			return w, true
		}
	}
	return w, true
}
