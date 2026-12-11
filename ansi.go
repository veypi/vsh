package vsh

// Streaming ANSI escape-sequence stripper for captured output.
//
// Non-interactive executions strip terminal control sequences from stdout and
// stderr so captured output is plain text. Pipeline data between commands and
// interactive sessions are untouched.

const (
	ansiESC = 0x1b
	ansiBEL = 0x07

	// ansiOSCMax bounds how many bytes an OSC string may carry before it is
	// replayed as ordinary text. Real OSC payloads (titles, hyperlinks) stay far
	// below it; the bound keeps an unterminated ESC ] from swallowing the rest
	// of the stream.
	ansiOSCMax = 4096
)

type ansiState uint8

const (
	ansiGround ansiState = iota
	ansiEscape
	ansiCSI
	ansiOSC
	ansiOSCEscape
)

// ansiStripper removes CSI and OSC escape sequences from a byte stream.
//
// It is a streaming state machine: a sequence may be split across calls.
//
// Recognized forms:
//
//   - CSI: ESC [ parameters intermediates final (0x40-0x7e)
//   - OSC: ESC ] ... terminated by BEL or ST (ESC \), bounded by ansiOSCMax
//
// Everything else passes through unchanged, including bare ESC bytes and
// two-byte nF sequences such as ESC ( B: stripping those would corrupt binary
// output, where they occur by chance. 8-bit C1 control bytes (0x9b CSI, 0x9d
// OSC) are not recognized either — they collide with UTF-8 continuation bytes.
//
// A malformed CSI (a byte that cannot continue it) drops the bytes seen so far
// and re-processes that byte as ordinary text, so a stray ESC [ never eats the
// content that follows it. An OSC string longer than ansiOSCMax is replayed as
// text for the same reason. A sequence still incomplete at end of stream is
// dropped, except for a lone ESC, which [ansiStripper.finish] returns.
type ansiStripper struct {
	state ansiState
	osc   []byte
}

// strip returns the bytes of p that are not part of a CSI or OSC sequence. The
// returned slice is freshly allocated and owned by the caller.
func (s *ansiStripper) strip(p []byte) []byte {
	out := make([]byte, 0, len(p))
	for _, b := range p {
		for {
			reprocess := false
			switch s.state {
			case ansiGround:
				if b == ansiESC {
					s.state = ansiEscape
				} else {
					out = append(out, b)
				}
			case ansiEscape:
				switch b {
				case '[':
					s.state = ansiCSI
				case ']':
					s.state = ansiOSC
					s.osc = append(s.osc[:0], ansiESC, ']')
				default:
					// Not a sequence this stripper removes: keep the ESC and
					// re-process the byte as text.
					out = append(out, ansiESC)
					s.state = ansiGround
					reprocess = true
				}
			case ansiCSI:
				switch {
				case b >= 0x20 && b <= 0x3f:
					// Parameter and intermediate bytes; keep consuming.
				case b >= 0x40 && b <= 0x7e:
					s.state = ansiGround
				default:
					s.state = ansiGround
					reprocess = true
				}
			case ansiOSC:
				if b == ansiBEL {
					s.state = ansiGround
					s.osc = s.osc[:0]
					break
				}
				if b == ansiESC {
					s.state = ansiOSCEscape
				}
				s.osc = append(s.osc, b)
				s.replayLongOSC(&out)
			case ansiOSCEscape:
				switch b {
				case '\\':
					s.state = ansiGround
					s.osc = s.osc[:0]
				case ansiESC:
					s.osc = append(s.osc, b)
					s.replayLongOSC(&out)
				default:
					s.state = ansiOSC
					s.osc = append(s.osc, b)
					s.replayLongOSC(&out)
				}
			}
			if !reprocess {
				break
			}
		}
	}
	return out
}

// replayLongOSC gives up on a pending OSC string that outgrew ansiOSCMax and
// appends it to out as text.
func (s *ansiStripper) replayLongOSC(out *[]byte) {
	if len(s.osc) <= ansiOSCMax {
		return
	}
	*out = append(*out, s.osc...)
	s.osc = s.osc[:0]
	s.state = ansiGround
}

// finish ends the stream and returns the bytes still held back: a lone ESC that
// never started a sequence is ordinary output, while an incomplete CSI or OSC
// sequence is dropped.
func (s *ansiStripper) finish() []byte {
	state := s.state
	s.state = ansiGround
	s.osc = s.osc[:0]
	if state == ansiEscape {
		return []byte{ansiESC}
	}
	return nil
}
