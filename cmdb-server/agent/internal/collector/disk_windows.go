//go:build windows

package collector

// collectDiskLinux 在 Windows 平台仅为满足编译引用，运行时不会被调用
// （collectDisk 按 runtime.GOOS 分发到 collectDiskWindows）。
func (c *Collector) collectDiskLinux(data map[string]any) (map[string]any, error) {
	return data, nil
}
