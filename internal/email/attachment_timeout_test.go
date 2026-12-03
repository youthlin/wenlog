package email

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAttachmentUploadCanExceedControlTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// 大于 TCP 发送缓冲区，使暂停读取确实阻塞上传，而非仅延迟服务器确认。
	attachment := bytes.Repeat([]byte("backup payload\n"), 600000)
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(smtpTimeout + 20*time.Second))
		reader := textproto.NewReader(bufio.NewReader(conn))
		fmt.Fprint(conn, "220 localhost SMTP\r\n")
		for {
			command, err := reader.ReadLine()
			if err != nil {
				done <- err
				return
			}
			switch {
			case strings.HasPrefix(command, "EHLO"), strings.HasPrefix(command, "HELO"), strings.HasPrefix(command, "MAIL FROM:"), strings.HasPrefix(command, "RCPT TO:"):
				fmt.Fprint(conn, "250 OK\r\n")
			case command == "DATA":
				fmt.Fprint(conn, "354 Send data\r\n")
				time.Sleep(smtpTimeout + time.Second)
				err := checkSlowAttachment(reader.DotReader(), attachment)
				if err != nil {
					done <- err
					return
				}
				fmt.Fprint(conn, "250 Queued\r\n")
			case command == "QUIT":
				fmt.Fprint(conn, "221 Bye\r\n")
				done <- nil
				return
			default:
				done <- fmt.Errorf("unexpected SMTP command %q", command)
				return
			}
		}
	}()
	cfg := Config{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, From: "sender@example.com"}
	started := time.Now()
	if err := cfg.SendWithAttachment("recipient@example.com", "Database backup", "Backup attached", "backup.db", attachment); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if time.Since(started) < smtpTimeout {
		t.Fatal("upload did not exceed the short SMTP control timeout")
	}
	t.Log("complete attachment delivered after server paused reading for " + strconv.Itoa(int(smtpTimeout.Seconds())+1) + " seconds")
}

func checkSlowAttachment(reader io.Reader, expected []byte) error {
	msg, err := mail.ReadMessage(reader)
	if err != nil {
		return err
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		return err
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	body, err := parts.NextPart()
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, body); err != nil {
		return err
	}
	file, err := parts.NextPart()
	if err != nil {
		return err
	}
	if file.FileName() != "backup.db" {
		return fmt.Errorf("wrong attachment name")
	}
	actual, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("attachment contents changed or truncated")
	}
	// 消费完 SMTP DATA，才能发送成功确认并读取后续 QUIT。
	_, err = io.Copy(io.Discard, reader)
	return err
}
