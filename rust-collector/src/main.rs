mod app_metrics;
mod models;
mod output;
mod system;

use anyhow::Result;
use clap::Parser;
use models::CollectorSummary;
use output::NdjsonWriter;
use std::time::{Duration, Instant};

#[derive(Parser, Debug)]
#[command(
    name = "metrics-collector",
    about = "High-speed system & app metrics collector — emits NDJSON on stdout",
    version = "0.1.0"
)]
struct Cli {
    /// Collection interval in milliseconds
    #[arg(short, long, default_value_t = 1000, env = "COLLECT_INTERVAL_MS")]
    interval_ms: u64,

    /// Run for this many seconds then exit (0 = run forever)
    #[arg(short = 'd', long, default_value_t = 0, env = "COLLECT_DURATION_SECS")]
    duration_secs: u64,

    /// Service name tag attached to app metrics
    #[arg(short, long, default_value = "api-server", env = "SERVICE_NAME")]
    service: String,

    /// Hostname / source tag (defaults to system hostname)
    #[arg(long, env = "HOSTNAME")]
    hostname: Option<String>,

    /// Disable system metrics (CPU, memory, disk, network)
    #[arg(long, default_value_t = false, env = "NO_SYSTEM_METRICS")]
    no_system: bool,

    /// Disable app-level simulated metrics
    #[arg(long, default_value_t = false, env = "NO_APP_METRICS")]
    no_app: bool,

    /// Print summary JSON to stderr on exit
    #[arg(long, default_value_t = true)]
    summary: bool,
}

#[tokio::main]
async fn main() -> Result<()> {
    let cli = Cli::parse();

    let hostname = cli
        .hostname
        .unwrap_or_else(|| hostname::get().map(|h| h.to_string_lossy().into()).unwrap_or_else(|_| "unknown".into()));

    let interval = Duration::from_millis(cli.interval_ms);
    let deadline = if cli.duration_secs > 0 {
        Some(Instant::now() + Duration::from_secs(cli.duration_secs))
    } else {
        None
    };

    let mut writer = NdjsonWriter::stdout();
    let mut sys_col = if !cli.no_system {
        Some(system::SystemCollector::new(hostname.clone()))
    } else {
        None
    };
    let mut app_col = if !cli.no_app {
        Some(app_metrics::AppCollector::new(cli.service.clone(), hostname.clone()))
    } else {
        None
    };

    let mut total_samples: u64 = 0;
    let mut rounds: u64 = 0;
    let mut errors: u64 = 0;
    let start = Instant::now();

    eprintln!(
        "{{\"level\":\"info\",\"msg\":\"metrics-collector started\",\"interval_ms\":{},\"service\":\"{}\",\"host\":\"{}\"}}",
        cli.interval_ms, cli.service, hostname
    );

    loop {
        let tick = Instant::now();

        if let Some(col) = &mut sys_col {
            match col.collect() {
                Ok(samples) => {
                    total_samples += samples.len() as u64;
                    if let Err(e) = writer.write_batch(&samples) {
                        eprintln!("{{\"level\":\"error\",\"msg\":\"write error\",\"err\":\"{e}\"}}");
                        errors += 1;
                    }
                }
                Err(e) => {
                    eprintln!("{{\"level\":\"warn\",\"msg\":\"system collect error\",\"err\":\"{e}\"}}");
                    errors += 1;
                }
            }
        }

        if let Some(col) = &mut app_col {
            match col.collect() {
                Ok(samples) => {
                    total_samples += samples.len() as u64;
                    if let Err(e) = writer.write_batch(&samples) {
                        eprintln!("{{\"level\":\"error\",\"msg\":\"write error\",\"err\":\"{e}\"}}");
                        errors += 1;
                    }
                }
                Err(e) => {
                    eprintln!("{{\"level\":\"warn\",\"msg\":\"app collect error\",\"err\":\"{e}\"}}");
                    errors += 1;
                }
            }
        }

        rounds += 1;

        if let Some(d) = deadline {
            if Instant::now() >= d {
                break;
            }
        }

        // Sleep for the remainder of the interval
        let elapsed = tick.elapsed();
        if elapsed < interval {
            tokio::time::sleep(interval - elapsed).await;
        }
    }

    if cli.summary {
        let summary = CollectorSummary {
            total_samples,
            collection_rounds: rounds,
            errors,
            duration_secs: start.elapsed().as_secs_f64(),
        };
        eprintln!("{}", serde_json::to_string(&summary)?);
    }

    Ok(())
}
