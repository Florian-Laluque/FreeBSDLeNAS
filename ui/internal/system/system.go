// Package system — collecte des informations machine pour le tableau de bord.
// Tout est best-effort : un sysctl absent ne doit pas casser la page.
package system

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Core struct {
	Index int
	Usage float64
	Temp  string
}

type Memory struct {
	Total uint64
	Used  uint64
	Free  uint64
}

type Swap struct {
	Total string
	Used  string
	Free  string
}

type Pool struct {
	Name      string
	Size      string
	Allocated string
	Free      string
	Health    string
}

type Info struct {
	Hostname       string
	ProductVersion string
	OSVersion      string
	BuildDate      string
	Platform       string
	System         string
	BIOS           string
	Time           string
	Uptime         string
	ConfigChanged  string
	CPUFreq        string
	CPUUsage       float64
	Cores          []Core
	Memory         Memory
	Swap           Swap
	LoadAvg        string
	Pools          []Pool
}

const ProductVersion = "0.1.0-mvp"

func run(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func sysctl(name string) string { return run("sysctl", "-n", name) }

func kenv(name string) string { return run("kenv", "-q", name) }

func parseBoottime(s string) time.Time {
	m := regexp.MustCompile(`sec = (\d+)`).FindStringSubmatch(s)
	if len(m) != 2 {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

func fmtUptime(d time.Duration) string {
	d = d.Round(time.Second)
	days := int(d.Hours()) / 24
	h := int(d.Hours()) % 24
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if days > 0 {
		return fmt.Sprintf("%dj %02dh %02dm %02ds", days, h, m, s)
	}
	return fmt.Sprintf("%02dh %02dm %02ds", h, m, s)
}

func fmtBytes(n uint64) string {
	const gi = 1024 * 1024 * 1024
	const mi = 1024 * 1024
	switch {
	case n >= gi:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gi))
	case n >= mi:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(mi))
	default:
		return fmt.Sprintf("%d KiB", n/1024)
	}
}

func cpuTimes() []uint64 {
	fields := strings.Fields(sysctl("kern.cp_times"))
	out := make([]uint64, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseUint(f, 10, 64)
		if err == nil {
			out = append(out, v)
		}
	}
	return out
}

func usage(before, after []uint64) (float64, []float64) {
	const states = 5 // user, nice, system, idle, interrupt (FreeBSD CPUSTATES)
	overall := 0.0
	var perCore []float64
	if len(after) < len(before) || len(before) == 0 {
		return 0, nil
	}
	for i := 0; i+states <= len(before) && i+states <= len(after); i += states {
		var total, idle uint64
		for j := 0; j < states; j++ {
			total += after[i+j] - before[i+j]
			if j == 3 {
				idle += after[i+j] - before[i+j]
			}
		}
		pct := 0.0
		if total > 0 {
			pct = 100 * float64(total-idle) / float64(total)
		}
		perCore = append(perCore, pct)
		overall += pct
	}
	if len(perCore) > 0 {
		overall /= float64(len(perCore))
	}
	return overall, perCore
}

func memory() Memory {
	phys, _ := strconv.ParseUint(sysctl("hw.physmem"), 10, 64)
	freePages, _ := strconv.ParseUint(sysctl("vm.stats.vm.v_free_count"), 10, 64)
	page, _ := strconv.ParseUint(sysctl("hw.pagesize"), 10, 64)
	if page == 0 {
		page = 4096
	}
	free := freePages * page
	used := uint64(0)
	if phys > free {
		used = phys - free
	}
	return Memory{Total: phys, Free: free, Used: used}
}

func swapInfo() Swap {
	out := run("swapinfo", "-k")
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) >= 4 && f[0] != "Device" {
			return Swap{Total: fmtBytes(parseKB(f[1])), Used: fmtBytes(parseKB(f[2])), Free: fmtBytes(parseKB(f[3]))}
		}
	}
	return Swap{}
}

func parseKB(s string) uint64 {
	v, _ := strconv.ParseUint(s, 10, 64)
	return v * 1024
}

func pools() []Pool {
	out := run("zpool", "list", "-H", "-o", "name,size,allocated,free,health")
	var res []Pool
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 {
			res = append(res, Pool{Name: f[0], Size: f[1], Allocated: f[2], Free: f[3], Health: f[4]})
		}
	}
	return res
}

// Collect rassemble les informations. cfgPath sert à dater la configuration.
func Collect(cfgPath string) Info {
	host, _ := os.Hostname()
	build := ""
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			build = st.ModTime().Format("2006-01-02 15:04:05")
		}
	}
	confChanged := ""
	if st, err := os.Stat(cfgPath); err == nil {
		confChanged = st.ModTime().Format("2006-01-02 15:04:05")
	} else {
		confChanged = "jamais (premier démarrage)"
	}

	before := cpuTimes()
	time.Sleep(250 * time.Millisecond)
	after := cpuTimes()
	cpuPct, corePct := usage(before, after)

	cores := make([]Core, 0, len(corePct))
	for i, pct := range corePct {
		temp := sysctl(fmt.Sprintf("dev.cpu.%d.temperature", i))
		if temp == "" {
			temp = "—"
		}
		cores = append(cores, Core{Index: i, Usage: pct, Temp: temp})
	}

	uptime := ""
	if boot := parseBoottime(sysctl("kern.boottime")); !boot.IsZero() {
		uptime = fmtUptime(time.Since(boot))
	}

	return Info{
		Hostname:       host,
		ProductVersion: ProductVersion,
		OSVersion:      run("uname", "-r"),
		BuildDate:      build,
		Platform:       fmt.Sprintf("%s / %s", run("uname", "-s"), run("uname", "-m")),
		System:         kenv("smbios.system.product"),
		BIOS:           kenv("smbios.bios.version"),
		Time:           time.Now().Format("2006-01-02 15:04:05 MST"),
		Uptime:         uptime,
		ConfigChanged:  confChanged,
		CPUFreq:        sysctl("hw.clockrate") + " MHz",
		CPUUsage:       cpuPct,
		Cores:          cores,
		Memory:         memory(),
		Swap:           swapInfo(),
		LoadAvg:        sysctl("vm.loadavg"),
		Pools:          pools(),
	}
}

func (m Memory) Percent() float64 {
	if m.Total == 0 {
		return 0
	}
	return 100 * float64(m.Used) / float64(m.Total)
}

func (m Memory) TotalText() string { return fmtBytes(m.Total) }
func (m Memory) UsedText() string  { return fmtBytes(m.Used) }
func (m Memory) FreeText() string  { return fmtBytes(m.Free) }
