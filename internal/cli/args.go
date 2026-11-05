package cli

import "strings"

// Option describes one command-line option.
type Option struct {
	Name  string // identifier reported in Arg.Name
	Short byte   // single-letter form, 0 if none
	Long  string // long form without "--", "" if none
	Value bool   // whether the option takes an argument
}

// Arg is one occurrence of an option, in command-line order.
type Arg struct {
	Name  string
	Value string
}

// Parse splits args into options and operands, GNU style:
//
//   - options may appear before, between or after operands;
//   - "--" ends option processing;
//   - short options may be bundled ("-qv");
//   - option values may be separate ("-d DIR", "--dest DIR") or attached
//     ("-dDIR", "--dest=DIR");
//   - a lone "-" is an operand.
//
// Errors are usage errors (*Error with ExitUsage).
func Parse(options []Option, args []string) ([]Arg, []string, error) {
	var parsed []Arg
	var operands []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return parsed, append(operands, args[i+1:]...), nil

		case strings.HasPrefix(arg, "--"):
			name, value, hasValue := strings.Cut(arg[2:], "=")
			opt := findLong(options, name)
			switch {
			case opt == nil:
				return nil, nil, UsageErrorf("unrecognized option '--%s'", name)
			case opt.Value && !hasValue:
				if i+1 == len(args) {
					return nil, nil, UsageErrorf("option '--%s' requires an argument", name)
				}
				i++
				value = args[i]
			case !opt.Value && hasValue:
				return nil, nil, UsageErrorf("option '--%s' doesn't allow an argument", name)
			}
			parsed = append(parsed, Arg{Name: opt.Name, Value: value})

		case len(arg) > 1 && arg[0] == '-':
			for j := 1; j < len(arg); j++ {
				opt := findShort(options, arg[j])
				if opt == nil {
					return nil, nil, UsageErrorf("invalid option '-%c'", arg[j])
				}
				if !opt.Value {
					parsed = append(parsed, Arg{Name: opt.Name})
					continue
				}
				// The rest of this argument, or else the next one, is the value.
				value := arg[j+1:]
				if value == "" {
					if i+1 == len(args) {
						return nil, nil, UsageErrorf("option '-%c' requires an argument", arg[j])
					}
					i++
					value = args[i]
				}
				parsed = append(parsed, Arg{Name: opt.Name, Value: value})
				j = len(arg)
			}

		default:
			operands = append(operands, arg)
		}
	}
	return parsed, operands, nil
}

func findLong(options []Option, name string) *Option {
	for i := range options {
		if options[i].Long != "" && options[i].Long == name {
			return &options[i]
		}
	}
	return nil
}

func findShort(options []Option, c byte) *Option {
	for i := range options {
		if options[i].Short != 0 && options[i].Short == c {
			return &options[i]
		}
	}
	return nil
}
