//! Kleia's document extractor: the bytes of a document on stdin, its text on
//! stdout, nothing else (no file system, no environment, no network: the
//! host grants none).
//!
//! A PDF is written page by page, in order, the pages separated by a form
//! feed (U+000C, removed from the text itself); a page with no reliable text
//! layer (scanned, image-only, unmapped fonts) is written empty. Any other
//! format anydoc reads is written as one Markdown text.
//!
//! The exit code tells the outcome; on a failure, stderr holds a JSON line
//! {"code": ..., "detail": ...} for the logs:
//! 0 ok, 1 malformed, 4 encrypted, 5 unsupported, 6 resource limit.

use std::io::{Read, Write};
use std::process::ExitCode;

use anydoc::{ConvertError, Format};
use pdf_inspector::PdfError;

const MALFORMED: u8 = 1;
const ENCRYPTED: u8 = 4;
const UNSUPPORTED: u8 = 5;
const RESOURCE_LIMIT: u8 = 6;

fn main() -> ExitCode {
    let mut input = Vec::new();
    if std::io::stdin().read_to_end(&mut input).is_err() {
        return fail(MALFORMED, "malformed", "stdin");
    }
    let hint = std::env::args().nth(1).and_then(|ext| Format::from_extension(&ext));
    let Some(format) = Format::from_bytes(&input).or(hint) else {
        return fail(UNSUPPORTED, "unsupported", "unrecognized content");
    };
    let text = if format == Format::Pdf { pdf_pages(&input) } else { document(&input, format) };
    match text {
        Ok(text) => {
            if std::io::stdout().write_all(text.as_bytes()).is_err() {
                return fail(MALFORMED, "malformed", "stdout");
            }
            ExitCode::SUCCESS
        }
        Err(code) => code,
    }
}

/// The text of each page of a PDF, separated by form feeds.
fn pdf_pages(input: &[u8]) -> Result<String, ExitCode> {
    let extraction = pdf_inspector::extract_pages_markdown_mem(input, None).map_err(|e| match e {
        PdfError::Encrypted => fail(ENCRYPTED, "encrypted", ""),
        other => fail(MALFORMED, "malformed", &other.to_string()),
    })?;
    let pages: Vec<String> = extraction
        .pages
        .iter()
        .map(|page| if page.needs_ocr { String::new() } else { page.markdown.replace('\u{c}', "") })
        .collect();
    Ok(pages.join("\u{c}"))
}

/// The Markdown of a document of any other format.
fn document(input: &[u8], format: Format) -> Result<String, ExitCode> {
    anydoc::to_markdown_bytes(input, format).map_err(|e| {
        let (n, code) = match &e {
            ConvertError::Encrypted => (ENCRYPTED, "encrypted"),
            ConvertError::Unsupported(_) => (UNSUPPORTED, "unsupported"),
            ConvertError::ResourceLimit { .. } => (RESOURCE_LIMIT, "resource_limit"),
            _ => (MALFORMED, "malformed"),
        };
        fail(n, code, &e.to_string())
    })
}

fn fail(n: u8, code: &str, detail: &str) -> ExitCode {
    eprintln!("{{\"code\":\"{code}\",\"detail\":{detail:?}}}");
    ExitCode::from(n)
}
