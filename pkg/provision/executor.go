package provision

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

/////////////////////////////////

// /////////////////////////////
func readStd(ctx context.Context, wg *sync.WaitGroup, color string, std io.ReadCloser, logger *log.Logger) {
	scanner := bufio.NewScanner(std)
	scanner.Split(func(data []byte, atEOF bool) (advance int, token []byte, err error) {
		if atEOF && len(data) == 0 {
			return 0, nil, errors.New("no more data")
		}
		if i := bytes.IndexByte(data, '\r'); i >= 0 {
			// We have a full Carriage-Retrun-terminated line.
			return i + 1, data[0 : i+1], nil
		}
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			// We have a full newline-terminated line.
			return i + 1, data[0 : i+1], nil
		}
		// If we're at EOF, we have a final, non-terminated line. Return it.
		if atEOF {
			return len(data), data, nil
		}
		// Request more data.
		return 0, nil, nil
	})
	defer wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		default:
			if !scanner.Scan() {
				return
			}
			readString := scanner.Text()
			line := fmt.Sprint(color, time.Now().Format(time.Kitchen), ": ", readString)
			fmt.Print(line)
			logger.Print(line)
		}
	}
}

// ///////////////////////////
func exec_shell(s, logFilePath string) error {
	cmdChan := make(chan *exec.Cmd, 1)
	go func() {
		// Sleep 3 hours with waking up myself periodlly
		for i := 0; i < 12; i++ {
			time.Sleep(15 * time.Minute)
			fmt.Println("Wake up myself...")
		}
		fmt.Println("Times out ! Force kill the go routine.")
		cmd := <-cmdChan
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			fmt.Printf("Failed to send SIGTERM to process: %v\n", err)
		}
	}()
	logFile, logger, err := prepareLogFile(logFilePath)
	if err != nil {
		return err
	}
	defer logFile.Close()
	err = runCommand(context.Background(), s, logger, cmdChan)
	time.Sleep(time.Second * 3) // wait for trap EXIT and logs finish writen in file.
	return err
}

func prepareLogFile(logFilePath string) (*os.File, *log.Logger, error) {
	logFilePath = strings.TrimSpace(logFilePath)
	if logFilePath == "" {
		return nil, nil, errors.New("empty logFilePath")
	}
	if !strings.HasSuffix(logFilePath, ".log") {
		return nil, nil, errors.New("logFilePath need .log format")
	}
	logFile, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, nil, err
	}
	logger := log.New(logFile, "", log.Lshortfile)

	return logFile, logger, nil
}

// ///////////////////////////
func runCommand(ctx context.Context, cmd string, logger *log.Logger, cmdChan chan<- *exec.Cmd) error {
	colorGreen := "\033[32m"
	colorYellow := "\033[33m"
	colorReset := "\033[0m"
	infoColor := colorGreen
	errorColor := colorYellow
	c := exec.CommandContext(ctx, "bash", "-c", cmd)
	// pass cmd by channel in order to exec TERM when time out.
	cmdChan <- c
	stdout, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := c.StderrPipe()
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	// one reading stderr, the other reads stdout
	wg.Add(2)

	defer fmt.Print(string(colorReset))

	go readStd(ctx, &wg, string(infoColor), stderr, logger)
	go readStd(ctx, &wg, string(errorColor), stdout, logger)
	// Use Start() instead of Run()
	signalChan := make(chan os.Signal, 1)
	signal.Notify(signalChan, os.Interrupt, syscall.SIGTERM)
	go func() {
		signal := <-signalChan
		fmt.Println("Sending termination signal to k8s-install process")
		if err := c.Process.Signal(signal); err != nil {
			fmt.Printf("Failed to send signal to process: %v\n", err)
		}
	}()
	err = c.Start()
	if err != nil {
		return err
	}
	// Wait Task completed
	err = c.Wait()
	if err != nil {
		return err
	}
	wg.Wait()

	//fmt.Print(cmd, " - Task completed.\n")
	return err
}
