package handlers

import (
	"context"
	"fmt"
	"log"
	"strings"
)

const tableIdcMachines = "idc_physical_machines"

// syncIdcMachinesOnIPDelete clears management_ip / out_of_band_ip on idc_physical_machines
// rows that reference any of the given (deleted) IP values from the IP model.
func syncIdcMachinesOnIPDelete(ctx context.Context, deletedIPs []string) {
	cleaned := make([]string, 0, len(deletedIPs))
	for _, ip := range deletedIPs {
		ip = strings.TrimSpace(ip)
		if ip != "" {
			cleaned = append(cleaned, ip)
		}
	}
	if len(cleaned) == 0 {
		return
	}

	placeholders := make([]string, 0, len(cleaned))
	for i := range cleaned {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
	}
	mgmtList := strings.Join(placeholders, ", ")
	oobList := make([]string, 0, len(cleaned))
	for i := range cleaned {
		oobList = append(oobList, fmt.Sprintf("$%d", len(cleaned)+i+1))
	}
	oobListStr := strings.Join(oobList, ", ")
	args := make([]any, 0, len(cleaned)*2)
	for _, ip := range cleaned {
		args = append(args, ip)
	}
	for _, ip := range cleaned {
		args = append(args, ip)
	}

	q := fmt.Sprintf(`UPDATE %s
		SET management_ip='', out_of_band_ip='', updated_at=CURRENT_TIMESTAMP
		WHERE management_ip IN (%s) OR out_of_band_ip IN (%s)`,
		tableIdcMachines, mgmtList, oobListStr)
	if _, err := DB.ExecContext(ctx, q, args...); err != nil {
		log.Printf("[idc-sync] clear machines on IP delete (%v): %v", cleaned, err)
	}
}

// syncIdcMachinesOnIPUpdate updates idc_physical_machines rows referencing oldIP so they
// reference newIP instead. When newIP is empty, the referencing fields are cleared.
func syncIdcMachinesOnIPUpdate(ctx context.Context, oldIP, newIP string) {
	oldIP = strings.TrimSpace(oldIP)
	newIP = strings.TrimSpace(newIP)
	if oldIP == "" || oldIP == newIP {
		return
	}
	if newIP == "" {
		syncIdcMachinesOnIPDelete(ctx, []string{oldIP})
		return
	}

	if _, err := DB.ExecContext(ctx, fmt.Sprintf(`UPDATE %s
		SET management_ip=$1, updated_at=CURRENT_TIMESTAMP
		WHERE management_ip=$2`, tableIdcMachines), newIP, oldIP); err != nil {
		log.Printf("[idc-sync] update machines management_ip %s -> %s: %v", oldIP, newIP, err)
	}
	if _, err := DB.ExecContext(ctx, fmt.Sprintf(`UPDATE %s
		SET out_of_band_ip=$1, updated_at=CURRENT_TIMESTAMP
		WHERE out_of_band_ip=$2`, tableIdcMachines), newIP, oldIP); err != nil {
		log.Printf("[idc-sync] update machines out_of_band_ip %s -> %s: %v", oldIP, newIP, err)
	}
}
