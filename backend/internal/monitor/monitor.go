package monitor

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/common"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

type DiskMetric struct {
	Mount       string  `json:"mount"`
	Fstype      string  `json:"fstype"`
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	UsedPercent float64 `json:"usedPercent"`
}

type HistoryPoint struct {
	Timestamp int64   `json:"timestamp"`
	CPU       float64 `json:"cpu"`
	Memory    float64 `json:"memory"`
	NetRxBps  float64 `json:"netRxBps"`
	NetTxBps  float64 `json:"netTxBps"`
}

type Snapshot struct {
	Timestamp     int64          `json:"timestamp"`
	Hostname      string         `json:"hostname"`
	OS            string         `json:"os"`
	Platform      string         `json:"platform"`
	KernelVersion string         `json:"kernelVersion"`
	Arch          string         `json:"arch"`
	Uptime        uint64         `json:"uptime"`
	CPUModel      string         `json:"cpuModel"`
	CPUCores      int            `json:"cpuCores"`
	CPUPercent    float64        `json:"cpuPercent"`
	Load1         float64        `json:"load1"`
	Load5         float64        `json:"load5"`
	Load15        float64        `json:"load15"`
	MemTotal      uint64         `json:"memTotal"`
	MemUsed       uint64         `json:"memUsed"`
	MemPercent    float64        `json:"memPercent"`
	DiskTotal     uint64         `json:"diskTotal"`
	DiskUsed      uint64         `json:"diskUsed"`
	DiskPercent   float64        `json:"diskPercent"`
	Disks         []DiskMetric   `json:"disks"`
	NetRxBps      float64        `json:"netRxBps"`
	NetTxBps      float64        `json:"netTxBps"`
	NetBytesRecv  uint64         `json:"netBytesRecv"`
	NetBytesSent  uint64         `json:"netBytesSent"`
	History       []HistoryPoint `json:"history"`
}

type ServiceStatus struct {
	AppID      int64  `json:"appId"`
	Title      string `json:"title"`
	URL        string `json:"url"`
	Online     bool   `json:"online"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	CheckedAt  int64  `json:"checkedAt"`
}

type Collector struct {
	mu           sync.RWMutex
	latest       Snapshot
	history      []HistoryPoint
	prevNetRecv  uint64
	prevNetSent  uint64
	prevNetTime  time.Time
	hasPrevNet   bool
	cpuModel     string
	cpuCores     int
	hostInfoOnce sync.Once
	hostname     string
	osName       string
	platform     string
	kernel       string
}

func NewCollector() *Collector {
	c := &Collector{
		history: make([]HistoryPoint, 0, 30),
	}
	c.collectOnce()
	return c
}

func (c *Collector) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.collectOnce()
			}
		}
	}()
}

func (c *Collector) Latest() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cp := c.latest
	cp.History = make([]HistoryPoint, len(c.history))
	copy(cp.History, c.history)
	return cp
}

func (c *Collector) collectOnce() {
	c.hostInfoOnce.Do(func() {
		if h, err := host.Info(); err == nil {
			c.hostname = h.Hostname
			c.osName = h.OS
			c.platform = strings.TrimSpace(h.Platform + " " + h.PlatformVersion)
			c.kernel = h.KernelVersion
		}
		if infos, err := cpu.Info(); err == nil && len(infos) > 0 {
			c.cpuModel = strings.TrimSpace(infos[0].ModelName)
		}
		if cores, err := cpu.Counts(true); err == nil {
			c.cpuCores = cores
		}
		if c.cpuCores == 0 {
			c.cpuCores = runtime.NumCPU()
		}
	})

	now := time.Now()
	snap := Snapshot{
		Timestamp:     now.UnixMilli(),
		Hostname:      c.hostname,
		OS:            c.osName,
		Platform:      c.platform,
		KernelVersion: c.kernel,
		Arch:          runtime.GOARCH,
		CPUModel:      c.cpuModel,
		CPUCores:      c.cpuCores,
	}

	if uptime, err := host.Uptime(); err == nil {
		snap.Uptime = uptime
	}

	if percents, err := cpu.Percent(0, false); err == nil && len(percents) > 0 {
		snap.CPUPercent = round1(percents[0])
	}

	if avg, err := load.Avg(); err == nil && avg != nil {
		snap.Load1 = round2(avg.Load1)
		snap.Load5 = round2(avg.Load5)
		snap.Load15 = round2(avg.Load15)
	}

	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		snap.MemTotal = vm.Total
		snap.MemUsed = vm.Used
		snap.MemPercent = round1(vm.UsedPercent)
	}

	snap.Disks, snap.DiskTotal, snap.DiskUsed, snap.DiskPercent = collectDisks()

	netCtx := context.Background()
	if hostNetProc := os.Getenv("HOST_NET_PROC"); hostNetProc != "" {
		netCtx = context.WithValue(netCtx, common.EnvKey, common.EnvMap{common.HostProcEnvKey: hostNetProc})
	}
	if ioStats, err := gnet.IOCountersWithContext(netCtx, false); err == nil && len(ioStats) > 0 {
		recv := ioStats[0].BytesRecv
		sent := ioStats[0].BytesSent
		snap.NetBytesRecv = recv
		snap.NetBytesSent = sent

		if c.hasPrevNet {
			dt := now.Sub(c.prevNetTime).Seconds()
			if dt > 0.1 {
				if recv >= c.prevNetRecv {
					snap.NetRxBps = round1(float64(recv-c.prevNetRecv) / dt)
				}
				if sent >= c.prevNetSent {
					snap.NetTxBps = round1(float64(sent-c.prevNetSent) / dt)
				}
			}
		}
		c.prevNetRecv = recv
		c.prevNetSent = sent
		c.prevNetTime = now
		c.hasPrevNet = true
	}

	point := HistoryPoint{
		Timestamp: snap.Timestamp,
		CPU:       snap.CPUPercent,
		Memory:    snap.MemPercent,
		NetRxBps:  snap.NetRxBps,
		NetTxBps:  snap.NetTxBps,
	}

	c.mu.Lock()
	c.latest = snap
	c.history = append(c.history, point)
	if len(c.history) > 30 {
		c.history = c.history[len(c.history)-30:]
	}
	c.mu.Unlock()
}

func collectDisks() ([]DiskMetric, uint64, uint64, float64) {
	parts, err := disk.Partitions(false)
	if err != nil {
		return nil, 0, 0, 0
	}

	seen := map[string]bool{}
	metrics := make([]DiskMetric, 0, len(parts))
	var totalAll, usedAll uint64

	for _, p := range parts {
		if seen[p.Device] {
			continue
		}
		// Skip virtual or snap filesystems on Linux containers/hosts
		fs := strings.ToLower(p.Fstype)
		if fs == "tmpfs" || fs == "devtmpfs" || fs == "squashfs" || fs == "overlay" || fs == "proc" || fs == "sysfs" {
			continue
		}
		usage, err := disk.Usage(p.Mountpoint)
		if err != nil || usage.Total == 0 {
			continue
		}
		seen[p.Device] = true
		metrics = append(metrics, DiskMetric{
			Mount:       p.Mountpoint,
			Fstype:      p.Fstype,
			Total:       usage.Total,
			Used:        usage.Used,
			UsedPercent: round1(usage.UsedPercent),
		})
		totalAll += usage.Total
		usedAll += usage.Used
	}

	// Fallback to root path inside Docker containers where only overlay is mounted
	if len(metrics) == 0 {
		rootPath := "/"
		if runtime.GOOS == "windows" {
			rootPath = "C:\\"
		}
		if usage, err := disk.Usage(rootPath); err == nil && usage.Total > 0 {
			metrics = append(metrics, DiskMetric{
				Mount:       rootPath,
				Fstype:      usage.Fstype,
				Total:       usage.Total,
				Used:        usage.Used,
				UsedPercent: round1(usage.UsedPercent),
			})
			totalAll = usage.Total
			usedAll = usage.Used
		}
	}

	var pct float64
	if totalAll > 0 {
		pct = round1(float64(usedAll) / float64(totalAll) * 100)
	}
	return metrics, totalAll, usedAll, pct
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}
