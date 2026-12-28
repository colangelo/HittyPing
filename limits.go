package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"time"
)

// minInterval keeps a typo (-i 0, -i 5us) from flooding a host.
const minInterval = 10 * time.Millisecond

// checkNumbers refuses flag values that no run can mean.
func (o *options) checkNumbers() error {
	switch {
	case *o.count < 0:
		return fmt.Errorf("-c/--count must be 0 (no limit) or more, got %d", *o.count)
	case *o.interval < minInterval:
		return fmt.Errorf("-i/--interval must be at least %v, got %v", minInterval, *o.interval)
	case *o.jitter < 0:
		return fmt.Errorf("-j/--jitter must be 0 or more, got %v", *o.jitter)
	case *o.timeout <= 0:
		return fmt.Errorf("-t/--timeout must be more than 0, got %v", *o.timeout)
	case *o.maxLoss < 0, *o.maxLoss > 100, math.IsNaN(*o.maxLoss):
		return fmt.Errorf("--max-loss must be a percentage from 0 to 100, got %v", *o.maxLoss)
	}
	return nil
}

// threshold returns the value of a threshold in ms: the flag when it is set, or
// else the env var, or else def. A flag of 0 counts as not set.
func threshold(flagName string, flagValue int64, envName string, def int64) (int64, error) {
	if flagValue < 0 {
		return 0, fmt.Errorf("%s must be 0 or more, got %d", flagName, flagValue)
	}
	if flagValue > 0 {
		return flagValue, nil
	}
	v := os.Getenv(envName)
	if v == "" {
		return def, nil
	}
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil || ms < 0 {
		return 0, fmt.Errorf("%s must be a whole number of ms, 0 or more, got %q", envName, v)
	}
	return ms, nil
}

// setThresholds applies -m, -g, -y and their env vars.
func (o *options) setThresholds() error {
	for _, t := range []struct {
		flagName, envName string
		flagValue         int64
		ms                *int64
	}{
		{"-m/--min", "HP_MIN", *o.minFlag, &minLatency},
		{"-g/--green", "HP_GREEN", *o.greenFlag, &greenThreshold},
		{"-y/--yellow", "HP_YELLOW", *o.yellowFlag, &yellowThreshold},
	} {
		v, err := threshold(t.flagName, t.flagValue, t.envName, *t.ms)
		if err != nil {
			return err
		}
		*t.ms = v
	}
	return nil
}
