use anyhow::Result;
use std::io::{self, BufWriter, Write};

use crate::models::MetricSample;

pub struct NdjsonWriter {
    writer: BufWriter<Box<dyn Write>>,
}

impl NdjsonWriter {
    pub fn stdout() -> Self {
        Self { writer: BufWriter::new(Box::new(io::stdout())) }
    }

    pub fn write_batch(&mut self, samples: &[MetricSample]) -> Result<()> {
        for s in samples {
            let line = serde_json::to_string(s)?;
            self.writer.write_all(line.as_bytes())?;
            self.writer.write_all(b"\n")?;
        }
        self.writer.flush()?;
        Ok(())
    }
}
