package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseOSC7501_REQ_INT_007(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		rest   string
		wantOK bool
		want   ProgramStatus
	}{
		{
			name:   "full key-value status",
			rest:   "state=working;message=Running go test ./...;agent=claude-code",
			wantOK: true,
			want:   ProgramStatus{State: "working", Message: "Running go test ./...", Agent: "claude-code"},
		},
		{
			name:   "status alias and msg alias",
			rest:   "status=BLOCKED;msg=Waiting for confirmation;program=codex",
			wantOK: true,
			want:   ProgramStatus{State: "blocked", Message: "Waiting for confirmation", Agent: "codex"},
		},
		{
			name:   "bare state shorthand",
			rest:   "done",
			wantOK: true,
			want:   ProgramStatus{State: "done"},
		},
		{
			name:   "error state",
			rest:   "state=error;message=build failed",
			wantOK: true,
			want:   ProgramStatus{State: "error", Message: "build failed"},
		},
		{
			name:   "clear releases authority",
			rest:   "state=clear",
			wantOK: true,
			want:   ProgramStatus{Clear: true},
		},
		{
			name:   "bare none releases authority",
			rest:   "none",
			wantOK: true,
			want:   ProgramStatus{Clear: true},
		},
		{
			name:   "empty releases authority",
			rest:   "   ",
			wantOK: true,
			want:   ProgramStatus{Clear: true},
		},
		{
			name:   "strips control chars and bidi from message",
			rest:   "state=working;message=ok\x1b[31m\n\t\u202ehi\x07",
			wantOK: true,
			want:   ProgramStatus{State: "working", Message: "ok[31m  hi"},
		},
		{
			name:   "truncates message to 240 runes",
			rest:   "state=working;message=" + strings.Repeat("á", 300),
			wantOK: true,
			want:   ProgramStatus{State: "working", Message: strings.Repeat("á", MaxOSCMessageRunes)},
		},
		{
			name:   "unknown state rejected",
			rest:   "state=teleporting;message=nope",
			wantOK: false,
		},
		{
			name:   "missing state rejected",
			rest:   "message=hello;agent=foo",
			wantOK: false,
		},
		{
			name:   "oversized payload rejected",
			rest:   "state=working;message=" + strings.Repeat("a", MaxOSCStatusPayloadBytes+10),
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseOSC7501(tc.rest)
			if ok != tc.wantOK {
				t.Fatalf("ParseOSC7501(%q) ok=%v, want %v (got=%+v)", tc.rest, ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got != tc.want {
				t.Fatalf("ParseOSC7501(%q) = %+v, want %+v", tc.rest, got, tc.want)
			}
			if utf8.RuneCountInString(got.Message) > MaxOSCMessageRunes {
				t.Fatalf("message rune count %d exceeds %d", utf8.RuneCountInString(got.Message), MaxOSCMessageRunes)
			}
		})
	}
}

func TestParseOSC94_REQ_INT_008(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		rest   string
		wantOK bool
		want   Progress
	}{
		{name: "clear", rest: "0", wantOK: true, want: Progress{State: ProgressNone, Percent: 0}},
		{name: "clear with trailing pct", rest: "0;50", wantOK: true, want: Progress{State: ProgressNone, Percent: 0}},
		{name: "normal 42", rest: "1;42", wantOK: true, want: Progress{State: ProgressNormal, Percent: 42}},
		{name: "normal default 0", rest: "1", wantOK: true, want: Progress{State: ProgressNormal, Percent: 0}},
		{name: "normal clamped high", rest: "1;150", wantOK: true, want: Progress{State: ProgressNormal, Percent: 100}},
		{name: "normal clamped low", rest: "1;-5", wantOK: true, want: Progress{State: ProgressNormal, Percent: 0}},
		{name: "error 80", rest: "2;80", wantOK: true, want: Progress{State: ProgressError, Percent: 80}},
		{name: "indeterminate", rest: "3", wantOK: true, want: Progress{State: ProgressIndeterminate, Percent: 0}},
		{name: "indeterminate ignores pct", rest: "3;77", wantOK: true, want: Progress{State: ProgressIndeterminate, Percent: 0}},
		{name: "paused 60", rest: "4;60", wantOK: true, want: Progress{State: ProgressPaused, Percent: 60}},
		{name: "empty rejected", rest: "", wantOK: false},
		{name: "invalid state rejected", rest: "9;50", wantOK: false},
		{name: "non-numeric percent rejected", rest: "1;abc", wantOK: false},
		{name: "oversized rejected", rest: "1;" + strings.Repeat("9", 100), wantOK: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseOSC94(tc.rest)
			if ok != tc.wantOK {
				t.Fatalf("ParseOSC94(%q) ok=%v, want %v (got=%+v)", tc.rest, ok, tc.wantOK, got)
			}
			if ok && got != tc.want {
				t.Fatalf("ParseOSC94(%q) = %+v, want %+v", tc.rest, got, tc.want)
			}
		})
	}
}
