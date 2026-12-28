module code.jonnify.com/ecd-runtime/apps/chatd

go 1.27.4

require (
	code.jonnify.com/ecd-id v0.12.1-0.20261207024118-1037cecd3734
	code.jonnify.com/ecd-runtime/apps v0.0.0
	code.jonnify.com/ecd-runtime/ecr v0.11.2-0.20261207025712-036addbe0604
	code.jonnify.com/mx-echo/v7 v7.4.0
)

require (
	code.jonnify.com/ecd-runtime v0.11.2-0.20261207025159-db37081e47d3 // indirect
	code.jonnify.com/ecd-runtime/sqlite v0.11.2-0.20261207025443-ed9a4b82c396 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/ncruces/go-strftime v0.1.9 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/exp v0.0.0-20250305212735-054e65f0b394 // indirect
	golang.org/x/sys v0.47.0 // indirect
	modernc.org/libc v1.62.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.9.1 // indirect
	modernc.org/sqlite v1.37.0 // indirect
)

replace (
	code.jonnify.com/ecd-runtime => ../../go
	code.jonnify.com/ecd-runtime/apps => ../
	code.jonnify.com/ecd-runtime/ecr => ../../go/ecr
	code.jonnify.com/ecd-runtime/sqlite => ../../go/sqlite
)
