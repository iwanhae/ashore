//go:build darwin

package menu

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "panel.h"
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"unsafe"

	"ashore/internal/series"
)

// Preview writes PNGs of the panel and the menu-bar image into dir.
func Preview(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	running, err := json.Marshal(runningFixture())
	if err != nil {
		return err
	}
	stopped, err := json.Marshal(series.Model{State: "stopped"})
	if err != nil {
		return err
	}
	errDoc, err := json.Marshal(errorFixture())
	if err != nil {
		return err
	}
	if err := render(running, filepath.Join(dir, "panel.png"), 0); err != nil {
		return err
	}
	if err := render(running, filepath.Join(dir, "panel-dark.png"), 1); err != nil {
		return err
	}
	if err := render(stopped, filepath.Join(dir, "stopped.png"), 0); err != nil {
		return err
	}
	if err := render(errDoc, filepath.Join(dir, "error.png"), 1); err != nil {
		return err
	}
	flat, err := json.Marshal(flatFixture())
	if err != nil {
		return err
	}
	if err := render(flat, filepath.Join(dir, "panel-flat.png"), 0); err != nil {
		return err
	}
	k8sRun, err := json.Marshal(k8sRunningFixture())
	if err != nil {
		return err
	}
	k8sStop, err := json.Marshal(series.K8sModel{State: "stopped", Port: 6443})
	if err != nil {
		return err
	}
	if err := renderTab(running, k8sRun, filepath.Join(dir, "panel-docker-k8s.png"), 1, 0); err != nil {
		return err
	}
	if err := renderTab(running, k8sRun, filepath.Join(dir, "panel-k8s-dark.png"), 1, 1); err != nil {
		return err
	}
	if err := renderTab(running, k8sStop, filepath.Join(dir, "panel-k8s-stopped.png"), 1, 1); err != nil {
		return err
	}
	if err := renderBar(running, filepath.Join(dir, "bar.png")); err != nil {
		return err
	}
	if err := renderBar(stopped, filepath.Join(dir, "bar-stopped.png")); err != nil {
		return err
	}
	return renderBar(errDoc, filepath.Join(dir, "bar-error.png"))
}

func errorFixture() series.Model {
	return series.Model{
		State: "stopped",
		Error: "Start failed: engine exited before dockerd was ready; see ~/.ashore/engine.log",
	}
}

func flatFixture() series.Model {
	n := 40
	zeros := wave(n, func(int) float64 { return 0 })
	mem := wave(n, func(int) float64 { return 17 * (1 << 20) })
	return series.Model{
		State: "running",
		Total: series.Row{
			CPU: "0%", Mem: "17 MB", Rx: "0 B/s", Tx: "0 B/s",
			CPUH: zeros, MemH: mem, RxH: zeros, TxH: zeros,
		},
		Rows: []series.Row{{
			Name: "dazzling_dijkstra", CPU: "0%", Mem: "17 MB", Rx: "0 B/s", Tx: "0 B/s",
			CPUH: zeros, MemH: mem, RxH: zeros, TxH: zeros,
		}},
	}
}

func render(doc []byte, path string, dark int) error {
	body := C.CString(string(doc))
	defer C.free(unsafe.Pointer(body))
	dst := C.CString(path)
	defer C.free(unsafe.Pointer(dst))
	if C.AshoreMenuRenderPNG(body, dst, C.int(dark)) == 0 {
		return fmt.Errorf("ashore: render %s", path)
	}
	return nil
}

func renderTab(dockerDoc, k8sDoc []byte, path string, dark, k8sTab int) error {
	var dPtr, kPtr *C.char
	if len(dockerDoc) > 0 {
		dPtr = C.CString(string(dockerDoc))
		defer C.free(unsafe.Pointer(dPtr))
	}
	if len(k8sDoc) > 0 {
		kPtr = C.CString(string(k8sDoc))
		defer C.free(unsafe.Pointer(kPtr))
	}
	dst := C.CString(path)
	defer C.free(unsafe.Pointer(dst))
	if C.AshoreMenuRenderTabPNG(dPtr, kPtr, dst, C.int(dark), C.int(k8sTab)) == 0 {
		return fmt.Errorf("ashore: render %s", path)
	}
	return nil
}

func renderBar(doc []byte, path string) error {
	body := C.CString(string(doc))
	defer C.free(unsafe.Pointer(body))
	dst := C.CString(path)
	defer C.free(unsafe.Pointer(dst))
	if C.AshoreMenuRenderBarPNG(body, dst) == 0 {
		return fmt.Errorf("ashore: render %s", path)
	}
	return nil
}

func runningFixture() series.Model {
	n := 36
	cpu := wave(n, func(i int) float64 { return 18 + 14*math.Sin(float64(i)/5) })
	mem := wave(n, func(i int) float64 { return 70*(1<<20) + float64(i)*(1<<20) })
	rx := wave(n, func(i int) float64 { return 8*(1<<10) + float64(i)*400 })
	tx := wave(n, func(i int) float64 { return 2*(1<<10) + float64(i)*80 })
	webCPU := wave(n, func(i int) float64 { return 12 + 8*math.Sin(float64(i)/4) })
	webMem := wave(n, func(i int) float64 { return 48 * (1 << 20) })
	webRx := wave(n, func(i int) float64 { return 6 * (1 << 10) })
	webTx := wave(n, func(i int) float64 { return 1500 })
	jobCPU := wave(n, func(i int) float64 { return 4 + float64(i)/6 })
	jobMem := wave(n, func(i int) float64 { return 22 * (1 << 20) })
	jobRx := wave(n, func(i int) float64 { return 2 * (1 << 10) })
	jobTx := wave(n, func(i int) float64 { return 400 })
	rows := []series.Row{
		{Name: "web", CPU: "20%", Mem: "48 MB", Rx: "6.0 KB/s", Tx: "1.5 KB/s", Ports: []uint16{9001}, CPUH: webCPU, MemH: webMem, RxH: webRx, TxH: webTx},
		{Name: "worker", CPU: "9.8%", Mem: "22 MB", Rx: "2.0 KB/s", Tx: "400 B/s", Ports: []uint16{8025, 1025, 1110}, CPUH: jobCPU, MemH: jobMem, RxH: jobRx, TxH: jobTx},
	}
	// Extra rows so the preview shows the scrolled rows area.
	for i := 1; i <= 6; i++ {
		ports := []uint16(nil)
		if i == 2 {
			// Exercise the "+N" overflow badge.
			ports = []uint16{3000, 3001, 3002, 3003}
		}
		rows = append(rows, series.Row{
			Name:  fmt.Sprintf("task-%d", i),
			CPU:   "1.2%",
			Mem:   "8 MB",
			Rx:    "120 B/s",
			Tx:    "60 B/s",
			Ports: ports,
			CPUH:  wave(n, func(int) float64 { return 1 + float64(i%4) }),
			MemH:  wave(n, func(int) float64 { return 8 * (1 << 20) }),
			RxH:   wave(n, func(int) float64 { return 120 }),
			TxH:   wave(n, func(int) float64 { return 60 }),
		})
	}
	return series.Model{
		State: "running",
		Total: series.Row{
			CPU: "32%", Mem: "92 MB", Rx: "22 KB/s", Tx: "4.8 KB/s",
			CPUH: cpu, MemH: mem, RxH: rx, TxH: tx,
		},
		Rows: rows,
	}
}

func k8sRunningFixture() series.K8sModel {
	n := 36
	totCPU := wave(n, func(i int) float64 { return 120 + 40*math.Sin(float64(i)/5) })
	totMem := wave(n, func(i int) float64 { return 380*(1<<20) + float64(i)*2*(1<<20) })
	apiCPU := wave(n, func(i int) float64 { return 48 + 18*math.Sin(float64(i)/4) })
	apiMem := wave(n, func(i int) float64 { return 142 * (1 << 20) })
	pgCPU := wave(n, func(i int) float64 { return 24 + 6*math.Cos(float64(i)/6) })
	pgMem := wave(n, func(i int) float64 { return 96 * (1 << 20) })
	jobCPU := wave(n, func(i int) float64 { return 8 })
	jobMem := wave(n, func(i int) float64 { return 28 * (1 << 20) })
	sysCPU := wave(n, func(i int) float64 { return 14 })
	sysMem := wave(n, func(i int) float64 { return 36 * (1 << 20) })
	return series.K8sModel{
		State:      "running",
		Version:    "v1.37.4",
		Port:       6443,
		NetEnabled: true,
		ReadyPods:  6,
		TotalPods:  7,
		CPU:        "142m",
		Mem:        "412 MB",
		CPUH:       totCPU,
		MemH:       totMem,
		Services: []series.ServiceRow{
			{Name: "api", Namespace: "default", Type: "ClusterIP", Address: "api.ashore.local:8080", URL: "http://api.ashore.local:8080", Ports: []int{8080}},
			{Name: "traefik", Namespace: "kube-system", Type: "LoadBalancer", Address: "traefik.kube-system.ashore.local", URL: "http://traefik.kube-system.ashore.local", Ports: []int{80, 443}},
			{Name: "postgres", Namespace: "staging", Type: "ClusterIP", Address: "postgres.staging.ashore.local:5432", URL: "http://postgres.staging.ashore.local:5432", Ports: []int{5432}},
		},
		Pods: []series.PodRow{
			{UID: "1", Name: "api-7d9f8b-x2k9q", Namespace: "default", Status: "Running", Health: "ok", Ready: "1/1", CPU: "48m", Mem: "142 MB", CPUH: apiCPU, MemH: apiMem},
			{UID: "2", Name: "postgres-0", Namespace: "staging", Status: "Running", Health: "ok", Ready: "1/1", CPU: "24m", Mem: "96 MB", CPUH: pgCPU, MemH: pgMem},
			{UID: "3", Name: "worker-sync-9c4f", Namespace: "staging", Status: "CrashLoopBackOff", Health: "err", Ready: "0/1", Restarts: 3, CPU: "8m", Mem: "28 MB", CPUH: jobCPU, MemH: jobMem},
			{UID: "4", Name: "coredns-6778b4b5cf-abc", Namespace: "kube-system", Status: "Running", Health: "ok", Ready: "1/1", System: true, CPU: "14m", Mem: "36 MB", CPUH: sysCPU, MemH: sysMem},
			{UID: "5", Name: "local-path-provisioner-1", Namespace: "kube-system", Status: "Running", Health: "ok", Ready: "1/1", System: true, CPU: "4m", Mem: "18 MB", CPUH: sysCPU, MemH: sysMem},
			{UID: "6", Name: "metrics-server-7b9d", Namespace: "kube-system", Status: "Running", Health: "ok", Ready: "1/1", System: true, CPU: "12m", Mem: "32 MB", CPUH: sysCPU, MemH: sysMem},
			{UID: "7", Name: "traefik-5c9b8d-xyz", Namespace: "kube-system", Status: "Running", Health: "ok", Ready: "1/1", System: true, CPU: "18m", Mem: "48 MB", CPUH: sysCPU, MemH: sysMem},
		},
	}
}

func wave(n int, fn func(int) float64) []any {
	out := make([]any, 100)
	for i := 0; i < n; i++ {
		out[100-n+i] = fn(i)
	}
	return out
}
