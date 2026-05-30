use anyhow::Result;
use chrono::Utc;
use sysinfo::{CpuRefreshKind, Disks, Networks, RefreshKind, System};

use crate::models::{Label, MetricKind, MetricSample};

pub struct SystemCollector {
    sys: System,
    disks: Disks,
    networks: Networks,
    hostname: String,
}

impl SystemCollector {
    pub fn new(hostname: String) -> Self {
        let mut sys = System::new_with_specifics(
            RefreshKind::new()
                .with_cpu(CpuRefreshKind::everything())
                .with_memory(),
        );
        // First refresh to prime CPU deltas
        sys.refresh_all();
        Self {
            sys,
            disks: Disks::new_with_refreshed_list(),
            networks: Networks::new_with_refreshed_list(),
            hostname,
        }
    }

    pub fn collect(&mut self) -> Result<Vec<MetricSample>> {
        let now = Utc::now();
        let source = self.hostname.clone();
        let mut samples: Vec<MetricSample> = Vec::new();

        // Refresh all subsystems
        self.sys.refresh_cpu_all();
        self.sys.refresh_memory();
        self.disks.refresh(false);
        self.networks.refresh(false);

        // ── CPU ──────────────────────────────────────────────────────────
        let cpu_count = self.sys.cpus().len() as f64;
        let cpu_usage: f64 = self.sys.cpus().iter().map(|c| c.cpu_usage() as f64).sum::<f64>()
            / cpu_count.max(1.0);
        samples.push(MetricSample {
            timestamp: now,
            name: "system.cpu.usage_pct".into(),
            value: (cpu_usage * 100.0).round() / 100.0,
            kind: MetricKind::Gauge,
            labels: vec![Label::new("cores", format!("{}", cpu_count as u32))],
            source: source.clone(),
        });

        for (i, cpu) in self.sys.cpus().iter().enumerate() {
            samples.push(MetricSample {
                timestamp: now,
                name: "system.cpu.core_usage_pct".into(),
                value: (cpu.cpu_usage() as f64 * 100.0).round() / 100.0,
                kind: MetricKind::Gauge,
                labels: vec![Label::new("core", format!("{i}"))],
                source: source.clone(),
            });
        }

        // ── Memory ───────────────────────────────────────────────────────
        let total_mem = self.sys.total_memory() as f64;
        let used_mem = self.sys.used_memory() as f64;
        let mem_pct = if total_mem > 0.0 { used_mem / total_mem * 100.0 } else { 0.0 };

        samples.push(MetricSample {
            timestamp: now,
            name: "system.memory.used_bytes".into(),
            value: used_mem,
            kind: MetricKind::Gauge,
            labels: vec![],
            source: source.clone(),
        });
        samples.push(MetricSample {
            timestamp: now,
            name: "system.memory.total_bytes".into(),
            value: total_mem,
            kind: MetricKind::Gauge,
            labels: vec![],
            source: source.clone(),
        });
        samples.push(MetricSample {
            timestamp: now,
            name: "system.memory.usage_pct".into(),
            value: (mem_pct * 100.0).round() / 100.0,
            kind: MetricKind::Gauge,
            labels: vec![],
            source: source.clone(),
        });

        // Swap
        let swap_total = self.sys.total_swap() as f64;
        let swap_used = self.sys.used_swap() as f64;
        if swap_total > 0.0 {
            samples.push(MetricSample {
                timestamp: now,
                name: "system.swap.usage_pct".into(),
                value: (swap_used / swap_total * 100.0 * 100.0).round() / 100.0,
                kind: MetricKind::Gauge,
                labels: vec![],
                source: source.clone(),
            });
        }

        // ── Disk ─────────────────────────────────────────────────────────
        for disk in &self.disks {
            let mount = disk.mount_point().to_string_lossy().to_string();
            // Only track real mounts
            if mount.starts_with("/proc") || mount.starts_with("/sys") || mount.starts_with("/dev/pts") {
                continue;
            }
            let total = disk.total_space() as f64;
            let avail = disk.available_space() as f64;
            let used = total - avail;
            let used_pct = if total > 0.0 { used / total * 100.0 } else { 0.0 };

            samples.push(MetricSample {
                timestamp: now,
                name: "system.disk.usage_pct".into(),
                value: (used_pct * 100.0).round() / 100.0,
                kind: MetricKind::Gauge,
                labels: vec![Label::new("mount", mount.clone())],
                source: source.clone(),
            });
            samples.push(MetricSample {
                timestamp: now,
                name: "system.disk.available_bytes".into(),
                value: avail,
                kind: MetricKind::Gauge,
                labels: vec![Label::new("mount", mount)],
                source: source.clone(),
            });
        }

        // ── Network ──────────────────────────────────────────────────────
        for (iface, data) in &self.networks {
            if iface == "lo" {
                continue;
            }
            samples.push(MetricSample {
                timestamp: now,
                name: "system.network.rx_bytes".into(),
                value: data.total_received() as f64,
                kind: MetricKind::Counter,
                labels: vec![Label::new("interface", iface.clone())],
                source: source.clone(),
            });
            samples.push(MetricSample {
                timestamp: now,
                name: "system.network.tx_bytes".into(),
                value: data.total_transmitted() as f64,
                kind: MetricKind::Counter,
                labels: vec![Label::new("interface", iface.clone())],
                source: source.clone(),
            });
        }

        Ok(samples)
    }
}
