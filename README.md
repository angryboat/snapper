# Snapper

Capture iOS & iPadOS screenshots from XCTest

## Building

`make build`

## Running

`./bin/snapper`

## Config

```yaml
# file: .snapper.yml
WorkingDir: ./SnapperExample
OutputDir: ./Screenshots
Devices:
  - Name: iPhone 17 Pro Max
    OS: iOS-26-0
    Appearance: dark
    Prefix: iPhone
  - Name: iPhone 17 Pro Max
    OS: iOS-26-0
    Appearance: light
    Prefix: iPhone
Project: SnapperExample.xcodeproj
Scheme: SnapperExample
StatusBar:
  Override: true
```
