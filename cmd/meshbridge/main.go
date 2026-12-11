package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"github.com/rbenzing/meshbridge/internal/application"
	"github.com/rbenzing/meshbridge/internal/vault"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"
)

const version = application.Version

func main() {
	noBrowser := flag.Bool("no-browser", false, "do not launch browser")
	showVersion := flag.Bool("version", false, "print version")
	historyFile := flag.String("history", "", "override legacy chat path (SQLite uses .sqlite3 suffix)")
	profileFile := flag.String("profiles", "", "override legacy profile path (SQLite uses .sqlite3 suffix)")
	keyExport := flag.String("key-export", "", "write a portable encrypted key backup to a new file")
	keyRestore := flag.String("key-restore", "", "restore a portable encrypted key backup to a missing key file")
	keyPath := flag.String("key-file", "", "key file path for offline recovery (default: the purpose's key file, see -key-list)")
	keyPurpose := flag.String("key-purpose", "", "encrypted store: "+strings.Join(vault.Purposes(), ", "))
	keyList := flag.Bool("key-list", false, "list every encrypted store's key purpose and key file")
	flag.Parse()
	if *keyList {
		files, e := application.KeyFiles(*historyFile, *profileFile)
		if e != nil {
			log.Fatal(e)
		}
		for _, f := range files {
			fmt.Printf("%s\t%s\n", f.Purpose, f.Path)
		}
		return
	}
	if *keyExport != "" || *keyRestore != "" || *keyPath != "" || *keyPurpose != "" {
		if (*keyExport == "") == (*keyRestore == "") || *keyPurpose == "" {
			log.Fatal("specify exactly one key operation and a key-purpose")
		}
		if *keyPath == "" {
			p, e := application.KeyFileFor(*keyPurpose, *historyFile, *profileFile)
			if e != nil {
				log.Fatal(e)
			}
			*keyPath = p
		}
		info, e := os.Stdin.Stat()
		if e != nil || info.Mode()&os.ModeCharDevice != 0 {
			log.Fatal("provide recovery passphrase through redirected stdin (not command arguments or interactive input)")
		}
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, 1027))
		if e != nil || len(raw) > 1026 {
			log.Fatal("invalid passphrase input")
		}
		defer clear(raw)
		pass := bytes.TrimSuffix(bytes.TrimSuffix(raw, []byte("\n")), []byte("\r"))
		if bytes.ContainsAny(pass, "\r\n") {
			log.Fatal("passphrase must be a single line")
		}
		if *keyExport != "" {
			e = vault.ExportRecovery(*keyPath, *keyExport, *keyPurpose, pass)
		} else {
			e = vault.RestoreRecovery(*keyPath, *keyRestore, *keyPurpose, pass)
		}
		if e != nil {
			clear(raw)
			log.Fatal(e)
		}
		fmt.Println("Key recovery operation completed; verify the matching database before relying on the backup.")
		return
	}
	if *showVersion {
		fmt.Println(version)
		return
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		log.Fatal(e)
	}
	var b [32]byte
	if _, e = rand.Read(b[:]); e != nil {
		log.Fatal(e)
	}
	token := hex.EncodeToString(b[:])
	host := l.Addr().String()

	a, err := application.Open(*historyFile, *profileFile)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			log.Print(err)
		}
	}()
	s := &http.Server{Handler: a.Handler(token, host), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	u := "http://" + host + "/#" + token
	fmt.Println("MeshBridge", version, "\nLocal session:", u)
	if !*noBrowser {
		var c *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
		case "darwin":
			c = exec.Command("open", u)
		default:
			c = exec.Command("xdg-open", u)
		}
		if c.Start() == nil {
			go c.Wait()
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()

		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.Shutdown(c)
	}()
	if e = s.Serve(l); e != nil && e != http.ErrServerClosed {
		log.Print(e)
	}
}
