# Third-party notices of the embedded document extractor

`internal/adapters/docextract/anydoc.wasm.gz` is this crate compiled to
WASI. It includes the Rust crates below, every one under a permissive
licence. The list is the output of
`cargo tree --target wasm32-wasip1 -e normal --prefix none -f '{p}|{l}'`
(build-time crates, such as proc macros, included); refresh it with each
`task anydoc:build` that changes `Cargo.lock`.

## anydoc

Built from the commit of its v0.2.5 tag with Kleia's changes,
`patches/anydoc.patch` (the shape of sheets, slides and speaker notes).

MIT License

Copyright (c) 2026 Sideguide Technologies Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## Crates

| Crate | Version | Licence |
|---|---|---|
| adler2 | v2.0.1 | 0BSD OR MIT OR Apache-2.0 |
| aes | v0.9.4 | MIT OR Apache-2.0 |
| aho-corasick | v1.1.5 | Unlicense OR MIT |
| alloc-no-stdlib | v2.0.4 | BSD-3-Clause |
| alloc-stdlib | v0.2.4 | BSD-3-Clause |
| anydoc | v0.2.5 | MIT |
| bitflags | v2.13.2 | MIT OR Apache-2.0 |
| block-buffer | v0.12.1 | MIT OR Apache-2.0 |
| block-padding | v0.4.2 | MIT OR Apache-2.0 |
| brotli-decompressor | v5.0.3 | BSD-3-Clause/MIT |
| bumpalo | v3.20.4 | MIT OR Apache-2.0 |
| cbc | v0.2.1 | MIT OR Apache-2.0 |
| cfb | v0.14.0 | MIT |
| cfg-if | v1.0.5 | MIT OR Apache-2.0 |
| chacha20 | v0.10.2 | MIT OR Apache-2.0 |
| cipher | v0.5.2 | MIT OR Apache-2.0 |
| const-oid | v0.10.3 | Apache-2.0 OR MIT |
| constant_time_eq | v0.6.1 | CC0-1.0 OR MIT-0 OR Apache-2.0 |
| cpubits | v0.1.1 | MIT OR Apache-2.0 |
| crc32fast | v1.5.5 | MIT OR Apache-2.0 |
| crypto-common | v0.2.2 | MIT OR Apache-2.0 |
| csv | v1.4.0 | Unlicense/MIT |
| csv-core | v0.1.13 | Unlicense/MIT |
| digest | v0.11.3 | MIT OR Apache-2.0 |
| ecb | v0.2.1 | MIT OR Apache-2.0 |
| encoding_rs | v0.8.44 | (Apache-2.0 OR MIT) AND BSD-3-Clause |
| equivalent | v1.0.3 | Apache-2.0 OR MIT |
| flate2 | v1.1.11 | MIT OR Apache-2.0 |
| fnv | v1.0.7 | Apache-2.0 / MIT |
| getrandom | v0.4.3 | MIT OR Apache-2.0 |
| hashbrown | v0.17.2 | MIT OR Apache-2.0 |
| hybrid-array | v0.4.15 | MIT OR Apache-2.0 |
| include_dir | v0.7.4 | MIT |
| include_dir_macros | v0.7.4 | MIT |
| indexmap | v2.14.2 | Apache-2.0 OR MIT |
| inout | v0.2.6 | MIT OR Apache-2.0 |
| itoa | v1.0.19 | MIT OR Apache-2.0 |
| log | v0.4.35 | MIT OR Apache-2.0 |
| lopdf | v0.45.0 | MIT |
| md-5 | v0.11.0 | MIT OR Apache-2.0 |
| memchr | v2.8.3 | Unlicense OR MIT |
| miniz_oxide | v0.9.1 | MIT OR Zlib OR Apache-2.0 |
| multiversion_no_op | v1.0.0 | Apache-2.0 OR MIT |
| nom | v8.0.0 | MIT |
| once_cell | v1.21.4 | MIT OR Apache-2.0 |
| pdf-inspector | v1.27.0 | MIT |
| proc-macro2 | v1.0.107 | MIT OR Apache-2.0 |
| quick-xml | v0.41.0 | MIT |
| quote | v1.0.47 | MIT OR Apache-2.0 |
| rand | v0.10.4 | MIT OR Apache-2.0 |
| rand_core | v0.10.1 | MIT OR Apache-2.0 |
| rangemap | v1.8.0 | MIT/Apache-2.0 |
| regex | v1.13.2 | MIT OR Apache-2.0 |
| regex-automata | v0.4.19 | MIT OR Apache-2.0 |
| regex-syntax | v0.8.12 | MIT OR Apache-2.0 |
| ryu | v1.0.23 | Apache-2.0 OR BSL-1.0 |
| scopeguard | v1.2.0 | MIT OR Apache-2.0 |
| serde_core | v1.0.229 | MIT OR Apache-2.0 |
| sha2 | v0.11.1 | MIT OR Apache-2.0 |
| simd-adler32 | v0.3.10 | MIT |
| stringprep | v0.1.5 | MIT/Apache-2.0 |
| syn | v2.0.119 | MIT OR Apache-2.0 |
| syn | v3.0.10 | MIT OR Apache-2.0 |
| thiserror | v2.0.21 | MIT OR Apache-2.0 |
| thiserror-impl | v2.0.21 | MIT OR Apache-2.0 |
| tinyvec | v1.13.3 | Zlib OR Apache-2.0 OR MIT |
| ttf-parser | v0.25.1 | MIT OR Apache-2.0 |
| typed-path | v0.13.0 | MIT OR Apache-2.0 |
| typenum | v1.20.1 | MIT OR Apache-2.0 |
| unicode-bidi | v0.3.18 | MIT OR Apache-2.0 |
| unicode-ident | v1.0.27 | (MIT OR Apache-2.0) AND Unicode-3.0 |
| unicode-normalization | v0.1.26 | (MIT OR Apache-2.0) AND Unicode-3.0 |
| unicode-properties | v0.1.5 | (MIT OR Apache-2.0) AND Unicode-3.0 |
| uuid | v1.29.3 | Apache-2.0 OR MIT |
| web-time | v1.1.0 | MIT OR Apache-2.0 |
| weezl | v0.2.1 | MIT OR Apache-2.0 |
| zeroize | v1.9.2 | Apache-2.0 OR MIT |
| zeroize_derive | v1.5.0 | Apache-2.0 OR MIT |
| zip | v9.8.1 | MIT |
| zlib-rs | v0.6.8 | Zlib |
| zopfli | v0.8.4 | Apache-2.0 |
