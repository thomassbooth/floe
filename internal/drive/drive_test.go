package drive

import (
	"strings"
	"testing"
	"time"
)

// What a program prints right before it exits reaches the screen. It did not once in some
// 300 times, so a mistake may take a few runs to show.
func TestTheLastWordsOfAProgramAreShown(t *testing.T) {
	t.Parallel()
	for range 100 {
		tm, err := Start(Options{Binary: "/bin/echo", Args: []string{"goodbye"}, Width: 20, Height: 5})
		if err != nil {
			t.Fatal(err)
		}
		<-tm.Done()
		for end := time.Now().Add(10 * time.Second); !strings.Contains(tm.Screen(), "goodbye"); {
			if time.Now().After(end) {
				t.Fatalf("the screen is %q", tm.Screen())
			}
			time.Sleep(time.Millisecond)
		}
		tm.Close()
	}
}
