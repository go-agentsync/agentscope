package guard

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-agentsync/agentscope/model"
)

var rnow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func ev(ago time.Duration, ses, gate string) Event {
	return Event{T: rnow.Add(-ago).Unix(), Session: ses, Gate: gate, Text: gate + " said no"}
}

func in(events ...Event) RefusalInput {
	return RefusalInput{Now: rnow, Events: events, Scanned: true, LogPath: "/nonexistent-agentscope-test/denials.jsonl"}
}

func TestRefusalsAreNotMeasuredBeforeThePassEnded(t *testing.T) {
	r := BuildRefusals(RefusalInput{Now: rnow, Events: []Event{ev(time.Minute, "s", GuardBash)}})
	if r.Cell.State != model.NotMeasured || len(r.Rows) != 0 || r.Cell.Reason == "" {
		t.Fatalf("%+v", r)
	}
}

func TestThreeRefusalsInFifteenMinutesAreABurst(t *testing.T) {
	r := BuildRefusals(in(ev(14*time.Minute, "s1", GuardBash), ev(7*time.Minute, "s1", GuardBash), ev(time.Minute, "s1", GuardBash)))
	if len(r.Rows) != 1 || r.Rows[0].Why != model.RefusalBurst || r.Rows[0].Count != 3 || r.Rows[0].Level() != model.LevelRed {
		t.Fatalf("%+v", r.Rows)
	}
}

func TestThreeRefusalsSpreadOverAnHourAreNotABurst(t *testing.T) {
	r := BuildRefusals(in(ev(60*time.Minute, "s1", GuardBash), ev(30*time.Minute, "s1", GuardBash), ev(time.Minute, "s1", GuardBash)))
	if len(r.Rows) != 1 || r.Rows[0].Why != "" || r.Rows[0].Level() != model.LevelGreen {
		t.Fatalf("%+v", r.Rows)
	}
}

func TestTwoGatesOneSessionDoNotAddUpToABurst(t *testing.T) {
	r := BuildRefusals(in(ev(3*time.Minute, "s1", GuardBash), ev(2*time.Minute, "s1", Recur), ev(time.Minute, "s1", GuardBash)))
	if len(r.Rows) != 2 {
		t.Fatalf("%+v", r.Rows)
	}
	for _, row := range r.Rows {
		if row.Why != "" {
			t.Fatalf("%+v", row)
		}
	}
}

func TestAStuckSessionIsRedWhenRefusedWithinFifteenMinutes(t *testing.T) {
	events := []Event{ev(10*time.Minute, "s1", GuardBash)}
	i := in(events...)
	i.Streaks = []Streak{{Session: "s1", N: 3, Last: rnow.Add(-10 * time.Minute).Unix()}}
	if r := BuildRefusals(i); r.Rows[0].Why != model.RefusalStuck {
		t.Fatalf("%+v", r.Rows)
	}
	i.Streaks = []Streak{{Session: "s1", N: 2, Last: rnow.Add(-10 * time.Minute).Unix()}}
	if r := BuildRefusals(i); r.Rows[0].Why != "" {
		t.Fatalf("a streak of 2 is not stuck: %+v", r.Rows)
	}
	i.Streaks = []Streak{{Session: "s1", N: 3, Last: rnow.Add(-16 * time.Minute).Unix()}}
	if r := BuildRefusals(i); r.Rows[0].Why != "" {
		t.Fatalf("an old streak is not stuck: %+v", r.Rows)
	}
}

func TestOnlyTheLatestGateOfAStuckSessionIsStuck(t *testing.T) {
	i := in(ev(9*time.Minute, "s1", Recur), ev(5*time.Minute, "s1", GuardBash))
	i.Streaks = []Streak{{Session: "s1", N: 3, Last: rnow.Add(-5 * time.Minute).Unix()}}
	r := BuildRefusals(i)
	var stuck []string
	for _, row := range r.Rows {
		if row.Why == model.RefusalStuck {
			stuck = append(stuck, row.Gate)
		}
	}
	if len(stuck) != 1 || stuck[0] != GuardBash {
		t.Fatalf("stuck gates %v", stuck)
	}
}

func TestEventsOutsideTheWindowAreIgnored(t *testing.T) {
	r := BuildRefusals(in(ev(3*time.Hour, "s1", GuardBash), ev(-time.Hour, "s1", GuardBash)))
	if len(r.Rows) != 0 || r.Cell.State != model.Measured {
		t.Fatalf("%+v", r)
	}
}

func TestExcerptsAreNewestFirstAndBounded(t *testing.T) {
	var es []Event
	for i := 1; i <= 8; i++ {
		es = append(es, ev(time.Duration(i)*time.Minute, "s1", GuardBash))
	}
	r := BuildRefusals(in(es...))
	ex := r.Rows[0].Excerpts
	if len(ex) != KeepExcerpts || ex[0].At != rnow.Add(-time.Minute).Unix() || ex[1].At >= ex[0].At {
		t.Fatalf("%+v", ex)
	}
}

func TestRowsAreOrderedAlarmsFirstThenNewest(t *testing.T) {
	r := BuildRefusals(in(
		ev(time.Minute, "s9", Recur),
		ev(30*time.Minute, "s2", GuardBash), ev(29*time.Minute, "s2", GuardBash), ev(28*time.Minute, "s2", GuardBash),
		ev(2*time.Minute, "s3", Recur),
		ev(2*time.Minute, "s3", GuardBash),
		ev(2*time.Minute, "s1", GuardBash),
	))
	var got []string
	for _, row := range r.Rows {
		got = append(got, row.Session+"/"+row.Gate)
	}
	want := []string{"s2/" + GuardBash, "s9/" + Recur, "s1/" + GuardBash, "s3/" + GuardBash, "s3/" + Recur}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func writeLog(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "denials.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func logLine(ago time.Duration) string {
	return `{"time":"` + rnow.Add(-ago).Format(time.RFC3339Nano) + `"}` + "\n"
}

func TestTheDenialLogIsCrossCheckedAndADisagreementIsShownNotAveraged(t *testing.T) {
	i := in(ev(time.Minute, "s1", Replystamp), ev(2*time.Minute, "s2", Replystamp))
	i.LogErr = ""
	i.LogPath = writeLog(t, logLine(time.Minute)+logLine(5*time.Hour)+"\n")
	r := BuildRefusals(i)
	if r.Check.State != model.LogOK || r.Check.Transcript != 2 || r.Check.Log != 1 || !r.Check.Disagree() {
		t.Fatalf("%+v", r.Check)
	}
	if r.Cell.State != model.Partial || !strings.Contains(r.Cell.Reason, "the transcripts say 2 refusal(s), its denial log 1") {
		t.Fatalf("%+v", r.Cell)
	}
}

func TestAgreeingCountsAreMeasured(t *testing.T) {
	i := in(ev(time.Minute, "s1", Replystamp))
	i.LogErr = ""
	i.LogPath = writeLog(t, logLine(time.Minute))
	if r := BuildRefusals(i); r.Cell.State != model.Measured || r.Check.Disagree() {
		t.Fatalf("%+v", r)
	}
}

func TestADenialLogThatIsMissingIsAbsentNotUnreadable(t *testing.T) {
	i := in()
	i.LogErr = ""
	i.LogPath = filepath.Join(t.TempDir(), "none.jsonl")
	r := BuildRefusals(i)
	if r.Check.State != model.LogAbsent || r.Cell.State != model.Measured {
		t.Fatalf("%+v", r)
	}
}

func TestACorruptDenialLogIsSaidAndStillCounted(t *testing.T) {
	i := in()
	i.LogErr = ""
	i.LogPath = writeLog(t, logLine(time.Minute)+"not json\n"+`{"time":"yesterday"}`+"\n")
	r := BuildRefusals(i)
	if r.Check.State != model.LogCorrupt || r.Check.Log != 1 || r.Cell.State != model.Partial || !strings.Contains(r.Cell.Reason, "2 line(s) are not records") {
		t.Fatalf("%+v", r)
	}
	if r.Check.Disagree() {
		t.Fatal("a corrupt log is not compared")
	}
}

func TestAnUnreadableOrOversizedDenialLogIsNotAZero(t *testing.T) {
	dir := t.TempDir() // a directory cannot be read as a file
	i := in()
	i.LogErr = ""
	i.LogPath = dir
	r := BuildRefusals(i)
	if r.Check.State != model.LogUnreadable || r.Cell.State != model.Partial || r.Check.Reason == "" {
		t.Fatalf("%+v", r)
	}
	big := filepath.Join(t.TempDir(), "big.jsonl")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxDenyLog + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	i.LogPath = big
	if r := BuildRefusals(i); r.Check.State != model.LogUnreadable || !strings.Contains(r.Check.Reason, "larger than 8 MiB") {
		t.Fatalf("%+v", r.Check)
	}
	i.LogPath = ""
	i.LogErr = "no config dir"
	if r := BuildRefusals(i); r.Check.State != model.LogUnreadable || r.Check.Reason != "no config dir" {
		t.Fatalf("%+v", r.Check)
	}
}

func TestAPathThroughAFileIsUnreadableNotAbsent(t *testing.T) {
	i := in()
	i.LogErr = ""
	i.LogPath = filepath.Join(writeLog(t, "x"), "denials.jsonl") // "not a directory"
	if r := BuildRefusals(i); r.Check.State != model.LogUnreadable || r.Check.Reason == "" {
		t.Fatalf("%+v", r.Check)
	}
}

func TestAnUnreadableLogFileIsCaughtAtReadTime(t *testing.T) {
	p := writeLog(t, logLine(time.Minute))
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(p); err == nil { // running as root: the mode does not bind
		f.Close()
		t.Skip("file mode is not enforced")
	}
	i := in()
	i.LogErr = ""
	i.LogPath = p
	if r := BuildRefusals(i); r.Check.State != model.LogUnreadable || r.Check.Reason != "permission denied" {
		t.Fatalf("%+v", r.Check)
	}
}

func TestUnreadableTranscriptsMakeTheViewPartial(t *testing.T) {
	i := in()
	i.Unreadable = 2
	if r := BuildRefusals(i); r.Cell.State != model.Partial || !strings.Contains(r.Cell.Reason, "2 transcript(s) could not be opened") {
		t.Fatalf("%+v", r.Cell)
	}
}

func TestCauseDropsThePathButKeepsOtherErrors(t *testing.T) {
	if got := cause(os.ErrInvalid); got != os.ErrInvalid.Error() {
		t.Fatalf("%q", got)
	}
}

func TestDenyLogPathIsUnderTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	t.Setenv("HOME", "/home/x")
	p, err := DenyLogPath()
	if err != nil || !strings.HasSuffix(p, filepath.Join("fleettools", "replystamp", "denials.jsonl")) {
		t.Fatalf("%q %v", p, err)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		return // the config directory does not come from HOME there
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if p, err := DenyLogPath(); err == nil {
		t.Fatalf("a path %q without a config directory", p)
	}
}

func TestRowsComeInTheSameOrderWhateverTheOrderTheyWereRead(t *testing.T) {
	// Events given newest first, spread over an hour: not a burst, and Last is the newest.
	r := BuildRefusals(in(ev(time.Minute, "s1", GuardBash), ev(30*time.Minute, "s1", GuardBash), ev(60*time.Minute, "s1", GuardBash)))
	if r.Rows[0].Why != "" || r.Rows[0].Last != rnow.Add(-time.Minute).Unix() {
		t.Fatalf("%+v", r.Rows[0])
	}
	// A calm row refused later, an alarmed one earlier: the alarmed one first, whatever
	// order the map hands them over.
	for i := 0; i < 40; i++ {
		r := BuildRefusals(in(
			ev(time.Minute, "calm", Recur),
			ev(40*time.Minute, "hot", Quotaclaim), ev(41*time.Minute, "hot", Quotaclaim), ev(42*time.Minute, "hot", Quotaclaim)))
		if len(r.Rows) != 2 || r.Rows[0].Session != "hot" || r.Rows[1].Session != "calm" {
			t.Fatalf("round %d: %+v", i, r.Rows)
		}
	}
	// Two calm rows: the newer first.
	for i := 0; i < 40; i++ {
		r := BuildRefusals(in(ev(5*time.Minute, "a", Recur), ev(time.Minute, "b", Recur)))
		if r.Rows[0].Session != "b" || r.Rows[1].Session != "a" {
			t.Fatalf("round %d: %+v", i, r.Rows)
		}
	}
	// Same instant: by session, then by gate.
	for i := 0; i < 40; i++ {
		r := BuildRefusals(in(ev(time.Minute, "s", GuardBash), ev(time.Minute, "s", Recur), ev(time.Minute, "a", Recur)))
		lo, hi := GuardBash, Recur
		if lo > hi {
			lo, hi = hi, lo
		}
		if r.Rows[0].Session != "a" || r.Rows[1].Gate != lo || r.Rows[2].Gate != hi {
			t.Fatalf("round %d: %+v", i, r.Rows)
		}
	}
}
