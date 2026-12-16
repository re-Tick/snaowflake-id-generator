package utils

import (
	"sync"
	"time"
)

const (
	customEpoch  int64 = 1672531200000 // Jan 1, 2023 UTC in ms
	sequenceMask int64 = 0xFFF         // 12 bits: 0..4095
)

var (
	mu            sync.Mutex
	lastTimestamp int64
	sequence      int64
)

func currentMillis() int64 {
	return time.Now().UnixMilli() - customEpoch
}

func waitNextMillis(last int64) int64 {
	now := currentMillis()
	for now <= last {
		time.Sleep(100 * time.Microsecond)
		now = currentMillis()
	}
	return now
}

// GenerateUniqueID generates a unique 64-bit Snowflake ID:
// - 1 bit sign (0)
// - 41 bits timestamp (ms since Jan 1, 2023)
// - 5 bits datacenter ID (0-31)
// - 5 bits worker ID (0-31)
// - 12 bits sequence number (0-4095)
func GenerateUniqueID(workerID, datacenterID int64) int64 {
	mu.Lock()
	defer mu.Unlock()

	now := currentMillis()
	if now < lastTimestamp {
		// Clock moved backward; wait until it catches up to avoid duplicates.
		now = waitNextMillis(lastTimestamp - 1)
	}

	if now == lastTimestamp {
		sequence = (sequence + 1) & sequenceMask
		if sequence == 0 {
			// Sequence overflowed 4096 in this millisecond; wait for next ms.
			now = waitNextMillis(lastTimestamp)
		}
	} else {
		sequence = 0
	}

	lastTimestamp = now
	return (now << 22) | ((datacenterID & 0x1F) << 17) | ((workerID & 0x1F) << 12) | sequence
}
