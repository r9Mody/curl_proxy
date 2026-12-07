package cli

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is the tool version, overridable at build time with -ldflags.
var Version = "0.1.0"

// dataKind distinguishes the three curl data flags, which treat @ and newlines
// differently.
type dataKind int

const (
	dataAscii  dataKind = iota // -d / --data: @file reads a file, newlines stripped
	dataRaw                    // --data-raw: @ is literal
	dataBinary                 // --data-binary: @file read verbatim
)

// dataItem is one occurrence of a data flag, resolved later.
type dataItem struct {
	kind  dataKind
	value string
}

// Options holds the parsed curl-compatible command line.
type Options struct {
	URL        string
	Method     string
	Headers    []string
	Data       []dataItem
	UserAgent  string
	User       string
	Cookie     string
	Referer    string
	Head       bool
	Include    bool
	Output     string
	RemoteName bool
	Silent     bool
	ShowError  bool
	Verbose    bool
	MaxTime    float64
	MaxTimeSet bool
	Location   bool
	Insecure   bool
	WriteOut   string
	Help       bool
	Version    bool
}

// usage is printed for -h/--help.
const usage = `curl_proxy - a curl-compatible CLI that routes HTTP requests through an
AWS API Gateway in a single region, so the target sees the gateway's IPs.

Usage:
  curl_proxy [options] <url>

Options:
  -X, --request <method>     HTTP method to use
  -H, --header <header>      Pass a custom header (repeatable)
  -d, --data <data>          HTTP POST data (@file reads a file, @- reads stdin)
      --data-raw <data>      Like --data but '@' is sent literally
      --data-binary <data>   Like --data but read verbatim (no newline stripping)
  -A, --user-agent <agent>   Set the User-Agent header
  -u, --user <user:password> Server user and password (sent as Basic auth)
  -b, --cookie <data>        Send cookies (Cookie header)
  -e, --referer <url>        Set the Referer header
  -I, --head                 Fetch headers only (HEAD request)
  -i, --include              Include response headers in the output
  -o, --output <file>        Write response body to a file
  -O, --remote-name          Write output to a file named like the remote file
  -s, --silent               Silent mode
  -S, --show-error           Show errors even when silent
  -v, --verbose              Make the operation more talkative (headers to stderr)
  -m, --max-time <seconds>   Maximum time allowed for the transfer
  -L, --location             Follow redirects (max 10)
  -k, --insecure             Skip TLS verification of the target
  -w, --write-out <format>   Print info after a completed transfer
  -h, --help                 Show this help and exit
      --version              Show version and exit

Note: API Gateway integrations time out after 29 seconds.
`

// Usage returns the help text.
func Usage() string { return usage }

// errUsage marks a parsing error that should print usage context.
type parseError struct{ msg string }

func (e *parseError) Error() string { return e.msg }

// Parse turns an argument slice (without the program name) into Options.
func Parse(args []string) (*Options, error) {
	o := &Options{}
	i := 0

	// next consumes the value for a flag that requires an argument. inline is
	// the value already attached (e.g. -Xvalue or --request=value), if any.
	next := func(flag, inline string, have bool) (string, error) {
		if have {
			return inline, nil
		}
		if i+1 >= len(args) {
			return "", &parseError{fmt.Sprintf("option %s: requires a value", flag)}
		}
		i++
		return args[i], nil
	}

	for ; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "--":
			// Everything after -- is positional.
			for j := i + 1; j < len(args); j++ {
				if err := o.addURL(args[j]); err != nil {
					return nil, err
				}
			}
			i = len(args)
		case strings.HasPrefix(arg, "--"):
			if err := o.parseLong(arg, next); err != nil {
				return nil, err
			}
		case arg == "-":
			if err := o.addURL(arg); err != nil {
				return nil, err
			}
		case strings.HasPrefix(arg, "-"):
			if err := o.parseShort(arg, next); err != nil {
				return nil, err
			}
		default:
			if err := o.addURL(arg); err != nil {
				return nil, err
			}
		}
	}

	return o, nil
}

func (o *Options) addURL(u string) error {
	if o.URL != "" {
		return &parseError{fmt.Sprintf("only one URL is supported, got %q and %q", o.URL, u)}
	}
	o.URL = u
	return nil
}

// parseLong handles --flag, --flag=value and --flag value forms.
func (o *Options) parseLong(arg string, next func(string, string, bool) (string, error)) error {
	name := strings.TrimPrefix(arg, "--")
	inline := ""
	have := false
	if idx := strings.IndexByte(name, '='); idx >= 0 {
		inline = name[idx+1:]
		name = name[:idx]
		have = true
	}

	switch name {
	case "request":
		v, err := next("--request", inline, have)
		if err != nil {
			return err
		}
		o.Method = v
	case "header":
		v, err := next("--header", inline, have)
		if err != nil {
			return err
		}
		o.Headers = append(o.Headers, v)
	case "data", "data-ascii":
		v, err := next("--data", inline, have)
		if err != nil {
			return err
		}
		o.Data = append(o.Data, dataItem{dataAscii, v})
	case "data-raw":
		v, err := next("--data-raw", inline, have)
		if err != nil {
			return err
		}
		o.Data = append(o.Data, dataItem{dataRaw, v})
	case "data-binary":
		v, err := next("--data-binary", inline, have)
		if err != nil {
			return err
		}
		o.Data = append(o.Data, dataItem{dataBinary, v})
	case "user-agent":
		v, err := next("--user-agent", inline, have)
		if err != nil {
			return err
		}
		o.UserAgent = v
	case "user":
		v, err := next("--user", inline, have)
		if err != nil {
			return err
		}
		o.User = v
	case "cookie":
		v, err := next("--cookie", inline, have)
		if err != nil {
			return err
		}
		o.Cookie = v
	case "referer", "referrer":
		v, err := next("--referer", inline, have)
		if err != nil {
			return err
		}
		o.Referer = v
	case "head":
		o.Head = true
	case "include":
		o.Include = true
	case "output":
		v, err := next("--output", inline, have)
		if err != nil {
			return err
		}
		o.Output = v
	case "remote-name":
		o.RemoteName = true
	case "silent":
		o.Silent = true
	case "show-error":
		o.ShowError = true
	case "verbose":
		o.Verbose = true
	case "max-time":
		v, err := next("--max-time", inline, have)
		if err != nil {
			return err
		}
		f, perr := strconv.ParseFloat(v, 64)
		if perr != nil {
			return &parseError{fmt.Sprintf("option --max-time: %q is not a number", v)}
		}
		o.MaxTime = f
		o.MaxTimeSet = true
	case "location":
		o.Location = true
	case "insecure":
		o.Insecure = true
	case "write-out":
		v, err := next("--write-out", inline, have)
		if err != nil {
			return err
		}
		o.WriteOut = v
	case "help":
		o.Help = true
	case "version":
		o.Version = true
	default:
		return &parseError{fmt.Sprintf("unknown option --%s", name)}
	}
	return nil
}

// boolShort is the set of short flags that take no argument.
var boolShort = map[byte]func(*Options){
	'I': func(o *Options) { o.Head = true },
	'i': func(o *Options) { o.Include = true },
	'O': func(o *Options) { o.RemoteName = true },
	's': func(o *Options) { o.Silent = true },
	'S': func(o *Options) { o.ShowError = true },
	'v': func(o *Options) { o.Verbose = true },
	'L': func(o *Options) { o.Location = true },
	'k': func(o *Options) { o.Insecure = true },
	'h': func(o *Options) { o.Help = true },
}

// parseShort handles a cluster of short flags such as -sS or -XGET. A flag that
// needs a value consumes the rest of the cluster as an inline value, or the
// next argument.
func (o *Options) parseShort(arg string, next func(string, string, bool) (string, error)) error {
	body := arg[1:]
	for p := 0; p < len(body); p++ {
		c := body[p]
		if fn, ok := boolShort[c]; ok {
			fn(o)
			continue
		}

		// Value-taking short flags. rest is anything after this character in
		// the same token, used as an inline value when present.
		rest := body[p+1:]
		have := rest != ""
		flag := "-" + string(c)

		switch c {
		case 'X':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Method = v
		case 'H':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Headers = append(o.Headers, v)
		case 'd':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Data = append(o.Data, dataItem{dataAscii, v})
		case 'A':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.UserAgent = v
		case 'u':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.User = v
		case 'b':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Cookie = v
		case 'e':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Referer = v
		case 'o':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.Output = v
		case 'm':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			f, perr := strconv.ParseFloat(v, 64)
			if perr != nil {
				return &parseError{fmt.Sprintf("option -m: %q is not a number", v)}
			}
			o.MaxTime = f
			o.MaxTimeSet = true
		case 'w':
			v, err := next(flag, rest, have)
			if err != nil {
				return err
			}
			o.WriteOut = v
		default:
			return &parseError{fmt.Sprintf("unknown option -%c", c)}
		}
		// A value-taking flag consumes the remainder of the cluster.
		return nil
	}
	return nil
}
