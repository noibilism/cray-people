//go:build ignore

// Emits encrypted payroll profile blobs for the synthetic scale tenant as TSV on stdout
// (employee_id, pay_enc, bank_enc, last4) plus one "MFA" line with the owner's encrypted TOTP secret.
// Run from backend/:  go run ../qa/perf/scale/gen/main.go <tenant-uuid> <n> <totp-base32>
// Uses the same per-tenant AES-256-GCM keys as the API (DATA_KEY from backend/.env or the environment).
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/google/uuid"

	"crayhr/app/core"
)

func main() {
	core.LoadDotEnv(".")
	cfg, err := core.LoadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	cr, err := core.NewCrypto(cfg.DataKeys)
	if err != nil {
		fmt.Fprintln(os.Stderr, "crypto:", err)
		os.Exit(1)
	}
	tid := uuid.MustParse(os.Args[1])
	n, _ := strconv.Atoi(os.Args[2])
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	mfa, err := cr.EncryptString(tid, "users.mfa_secret", os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintf(w, "MFA\t%s\n", mfa)
	for i := 0; i < n; i++ {
		b, _ := json.Marshal(map[string]any{"gross_minor": int64(40000000 + (i%900)*100000)})
		pay, err := cr.Encrypt(tid, "payroll.profile.pay", b)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		acct := fmt.Sprintf("%010d", 1000000000+i)
		bank, err := cr.EncryptString(tid, "payroll.profile.bank", acct)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintf(w, "EMP\t%d\t%s\t%s\t%s\n", i, pay, bank, acct[6:])
	}
}
