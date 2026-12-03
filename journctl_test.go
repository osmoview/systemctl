package systemctl

import (
	"bufio"
	"strconv"
	"testing"
	"time"
)

func TestJournalGetLatest100(t *testing.T) {
	j := NewDefaultJournal()
	// Use a fixed cutoff so new entries cannot change the window between reads.
	opt := JournalGetOpt{Lines: "100"}
	msgs, err := j.Get(opt)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) == 0 {
		t.Skip("no readable journal entries before the cutoff")
	}

	for _, m := range msgs {
		n, _ := strconv.Atoi(m.Timestamp)
		t.Log(time.UnixMicro(int64(n)), m.Message)
	}
}

func TestJournalctl(t *testing.T) {
	j := NewDefaultJournal()
	msgs, close, err := j.Stream(JournalGetOpt{Unit: "systemd-logind"})
	if err != nil {
		t.Error(err)
		t.FailNow()
	}

	buf := bufio.NewScanner(msgs)

	go func() {
		time.Sleep(2 * time.Second)
		close()
	}()

	for buf.Scan() {
		m, err := j.DecodeMsgString(buf.Bytes())
		if err != nil {
			t.Error(err)
		}
		n, _ := strconv.Atoi(m.Timestamp)
		t.Log(time.UnixMicro(int64(n)), m.Message)
	}
}
