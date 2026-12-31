# Subtitle Shift

Subtitle Shift moves all entries in an SRT (`.srt`) or WebVTT (`.vtt`) subtitle file by the same amount. Use it when subtitles consistently appear before or after the corresponding speech, for example when a copy of a video has a longer intro. It saves a separate subtitle file and leaves the original intact. Processing takes place locally and works offline.

A fixed adjustment works when the timing difference stays roughly the same throughout the video. Drift correction, automatic synchronisation, frame-rate conversion and subtitle format conversion are outside its scope.

## Get Subtitle Shift

These are the planned v1.0.0 archives. Check [GitHub Releases](https://github.com/k-dawg23/subtitle-shift/releases) for availability. Each archive is intended to contain a standalone executable, this README and the MIT licence. Running a prebuilt executable requires no Go installation.

| Target | Planned archive |
| --- | --- |
| Linux amd64 (x86-64) | `subtitle-shift-v1.0.0-linux-amd64.tar.gz` |
| Windows amd64 (x86-64) | `subtitle-shift-v1.0.0-windows-amd64.zip` |
| macOS arm64 (Apple silicon) | `subtitle-shift-v1.0.0-darwin-arm64.tar.gz` |

Development builds have been verified natively on Ubuntu 24.04 amd64 and Windows 11 amd64, with additional Windows Server 2025 amd64 checks in GitHub Actions. macOS verification has used native macOS 26 arm64 GitHub Actions runners. These are the environments tested so far. Compatibility with other OS versions and architectures remains unverified, as does the installation of the exact release archives.

When the release is available, download the archive for your platform and `SHA256SUMS.txt` from the same release. Run the command for your platform from the download directory. Compare the full hash with the entry for that exact archive in `SHA256SUMS.txt`. If the hashes differ, discard the archive and download it again. A matching hash checks integrity against the manifest. Publisher authentication requires a trusted source for the archive and manifest.

### Linux amd64

```sh
sha256sum subtitle-shift-v1.0.0-linux-amd64.tar.gz
```

After checking the hash, extract the archive with `tar -xzf subtitle-shift-v1.0.0-linux-amd64.tar.gz` and open a terminal in the extracted directory that contains `subtitle-shift`. The tar archive is intended to preserve executable permissions. If extraction loses them, run `chmod u+x ./subtitle-shift`.

```sh
./subtitle-shift --version
./subtitle-shift --offset 2s '/path/to/My captions.srt'
```

### Windows amd64

In PowerShell, calculate the archive hash.

```powershell
Get-FileHash -Algorithm SHA256 .\subtitle-shift-v1.0.0-windows-amd64.zip
```

After checking the hash, extract the ZIP with File Explorer's **Extract All** or `Expand-Archive -Path .\subtitle-shift-v1.0.0-windows-amd64.zip`. Open PowerShell in the extracted directory that contains `subtitle-shift.exe`. An ordinary, non-elevated PowerShell session is sufficient when you have access to the files and the output directory.

```powershell
.\subtitle-shift.exe --version
.\subtitle-shift.exe --offset 2s 'C:\path\to\My captions.srt'
```

### macOS arm64

```sh
shasum -a 256 subtitle-shift-v1.0.0-darwin-arm64.tar.gz
```

After checking the hash, extract the archive with `tar -xzf subtitle-shift-v1.0.0-darwin-arm64.tar.gz` and open Terminal in the extracted directory that contains `subtitle-shift`. If extraction loses the executable permission, run `chmod u+x ./subtitle-shift`.

```sh
./subtitle-shift --version
./subtitle-shift --offset 2s '/path/to/My captions.srt'
```

The planned macOS executable has no Developer ID signing or Apple notarisation. Downloads can carry quarantine information, and Gatekeeper may block execution. Hosted native tests do not establish how a downloaded archive behaves on a user's Mac. If execution is blocked, check the download source and hash and consult [Apple's guidance on opening apps safely](https://support.apple.com/en-gb/102445). Keep system-wide security protections enabled.

## Usage

Supply exactly one input file and put all options before it. The examples use `./subtitle-shift` from the executable's directory on Linux or macOS. In Windows PowerShell use `.\subtitle-shift.exe`. Quote paths that contain spaces.

| Option | What it does |
| --- | --- |
| `--offset <duration>` | Required. A positive offset moves subtitles later, a negative one moves them earlier, and `0` makes an identical copy of a supported file. |
| `--output <path>` | Choose the name and location of the output file. |
| `--negative-policy <policy>` | Use `clip` (the default) or `error` to handle adjusted times before zero. |
| `--force` | Allow replacement of an eligible existing output file. |
| `--help` | Show help. Use it on its own. |
| `--version` | Show the version. Use it on its own. |
| `--` | End option parsing before the input filename. Use it if the filename begins with `-`. |

Options that take a value accept both `--name value` and `--name=value`. Supply each option at most once.

### Examples

If subtitles appear two seconds too early, move them two seconds later. This creates `captions-shifted.srt` beside `captions.srt`.

```sh
./subtitle-shift --offset 2s captions.srt
```

If subtitles appear 750 milliseconds too late, move them earlier and name the output `earlier.vtt`. The explicit `clip` uses the default behaviour at the beginning of the video.

```sh
./subtitle-shift --offset=-750ms --negative-policy clip --output earlier.vtt captions.vtt
```

To stop if any time would move below zero, choose `error`. If that occurs, the command exits with status `1` and leaves the destination untouched.

```sh
./subtitle-shift --offset=-750ms --negative-policy error --output strict.vtt captions.vtt
```

Use combined units to move subtitles one minute and thirty seconds later. Use a zero offset to check a file against the supported structure and write an unchanged copy.

```sh
./subtitle-shift --offset 1m30s --output delayed.srt captions.srt
./subtitle-shift --offset 0 --output checked.srt captions.srt
```

Use `--force` when intentionally replacing a separate output you made earlier, such as `delayed.srt` above. The original is protected even through a different name that refers to it.

```sh
./subtitle-shift --force --offset 1.5s --output delayed.srt captions.srt
```

Use `--` to pass an input filename beginning with `-`.

```sh
./subtitle-shift --offset 1s -- -captions.srt
```

## Timing and supported files

Offsets have millisecond precision. Use whole-number hours (`h`), minutes (`m`), seconds (`s`) or milliseconds (`ms`). Seconds also accept one to three decimal places, as in `1.5s`. Combine components without spaces, as in `1h2m3.125s`. A single leading `+` or `-` applies to the whole duration. Bare `0` and zero-valued expressions such as `0ms` are valid. Other values require units. Sub-millisecond values and arithmetic outside the signed millisecond range are rejected.

The supported timestamps run from zero through 99 hours, 59 minutes and 59.999 seconds. Each entry's end must be later than its start. Entries may overlap. Retained timestamps beyond the supported range cause the operation to fail.

- **SRT** uses `HH:MM:SS,mmm`. Each entry needs a numeric identifier, a timing line and text. Entries are separated by blank lines. Timing-line extensions, including coordinates, are unsupported.
- **WebVTT** uses `MM:SS.mmm` or `HH:MM:SS.mmm`. An hour field is required at one hour and above. Cue starts must be in nondecreasing order. The supported subset includes a `WEBVTT` header with optional text on the same line, optional cue identifiers, supported cue settings, `NOTE` blocks, and supported `STYLE` and `REGION` blocks before the first cue. Multiline headers, `X-TIMESTAMP-MAP`, inline timestamp tags and unsupported settings or block structures are rejected.

With `clip`, an entry is removed if its adjusted end is at or before zero. An entry that crosses zero is shortened to start at zero. With `error`, any adjusted endpoint below zero stops the entire operation. An adjusted start at exactly zero is valid under either policy.

SRT must contain at least one entry before and after processing. If any entries are removed, the retained SRT entries are numbered from 1. Otherwise the original identifiers are kept. A supported WebVTT file may contain no cues, and a WebVTT adjustment may remove every cue. WebVTT identifiers are preserved on retained cues.

Subtitle Shift preserves retained text, Unicode, inline formatting, cue order, timing-line spacing and supported WebVTT settings and metadata. A shift changes the timestamps, any removed entries and associated separators, and SRT identifiers when renumbering is required. The file's initial UTF-8 byte-order mark (BOM), line-ending style and presence or absence of a final newline are preserved. A successful zero-offset run copies the file byte for byte.

Input must be readable UTF-8 and at most 16 MiB (16,777,216 bytes), including any BOM. Use consistent LF or CRLF line endings. Mixed line endings, standalone carriage returns, malformed structures and unsupported input are rejected. Validation checks the structural and timing rules Subtitle Shift supports. Full standards conformance, subtitle markup and CSS validation are outside its scope.

## Output and file protection

By default, the output is written beside the input, with `-shifted` inserted before its extension. A relative `--output` path is resolved from the current working directory. The input extension must be `.srt` or `.vtt`, and the output extension must match it, ignoring case. The destination directory must already exist and allow file creation.

Subtitle Shift opens the input read-only. An input symlink can be used if it resolves to an eligible regular file whose identity can be established. An existing output is protected by default. `--force` permits replacement only when the destination is an eligible regular file separate from the input. The application rejects paths referring to the same input, including hard-link aliases, and fails when it cannot establish reliable file identity. It rejects destination symlinks, including dangling links, as well as directories, special files and unsupported Windows reparse points.

The application finishes the transformation in memory before creating a temporary file in the destination directory. A file with many short entries can need substantially more memory than its size on disk. Subtitle Shift writes and closes the temporary file, rechecks the destination, then publishes the result. The default route requires hard-link support to create the final name without replacing a file already there. The `--force` route uses a same-directory rename and does not pre-delete the old destination. If the required operation is unavailable, Subtitle Shift reports a failure without falling back to a direct write at the destination.

On Unix, the temporary file is created with a requested mode of `0600`, subject to the creation mask and filesystem behaviour. On Windows, the output security descriptor follows file creation in the destination directory. Forced replacement publishes a new file. Its permissions, metadata and ACL may differ from those of the previous destination.

Use a local filesystem with stable ancestor directories. Protection has been verified on the tested ext4, NTFS and APFS configurations. Behaviour on arbitrary remote or other untested filesystems is unverified. Universal atomicity, crash durability and protection against hostile concurrent path changes are outside the protection model.

## Exit status and messages

| Status | Meaning |
| --- | --- |
| `0` | Processing succeeded, or help or version was displayed. |
| `1` | Validation, processing, a file operation or writing a message failed. |
| `2` | The command or an option was invalid. |

Success summaries, help and version go to standard output. Diagnostics go to standard error. A failure can occur after the output was saved, for example if the temporary file could not be removed or writing the summary returned an error. The diagnostic identifies output already saved in those cases. Summaries and diagnostics are written for people and may change between versions. Subtitle data is read and written through files.

## Build from source

Clone the repository and select the source you want to build. Before v1.0.0 is available, use the `implementation` branch. Once a release is available, check out its tag to build that version.

```sh
git clone https://github.com/k-dawg23/subtitle-shift.git
cd subtitle-shift
git switch implementation
```

Run the build commands from the repository root with Go 1.27.4 on your `PATH`. `GOTOOLCHAIN=local` keeps Go from selecting or downloading another toolchain. The application uses only the Go standard library.

Linux or macOS:

```sh
export GOTOOLCHAIN=local CGO_ENABLED=0
go version
go build -trimpath -o subtitle-shift ./cmd/subtitle-shift
go test ./...
go vet ./...
gofmt -l cmd internal feasibility
./subtitle-shift --version
```

Windows PowerShell:

```powershell
$env:GOTOOLCHAIN = 'local'
$env:CGO_ENABLED = '0'
go version
go build -trimpath -o subtitle-shift.exe ./cmd/subtitle-shift
go test ./...
go vet ./...
gofmt -l cmd internal feasibility
.\subtitle-shift.exe --version
```

`go version` should report `go1.27.4` for your target. `gofmt -l` lists files that need formatting. Ordinary builds report `subtitle-shift dev`. To build a local version-stamped executable, substitute the following build command and keep the same Go settings. Use `subtitle-shift.exe` as the output filename on Windows.

```sh
go build -trimpath -ldflags '-X github.com/k-dawg23/subtitle-shift/internal/cli.Version=v1.0.0' -o subtitle-shift ./cmd/subtitle-shift
```

A version stamp sets the value displayed by `--version`. Official releases come from a designated source revision and use verified native archives and published checksums.

## Licence

Subtitle Shift is available under the [MIT licence](LICENSE).
