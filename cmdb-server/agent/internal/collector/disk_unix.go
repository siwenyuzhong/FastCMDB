//go:build !windows

package collector

func (c *Collector) collectDiskLinux(data map[string]any) (map[string]any, error) {
	partitions, err := scanDiskPartitions()
	if err != nil {
		return data, err
	}
	data["disk_partitions"] = partitions
	applyDiskAggregates(data, partitions)
	return data, nil
}
