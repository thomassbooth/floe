package process

import (
	"os"
	"strconv"
)

func look(pid int) (state, error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return state{}, err
	}
	return parseStat(string(raw))
}
