package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type promptIO struct {
	in  *bufio.Reader
	out io.Writer
}

func newPromptIO(in io.Reader, out io.Writer) *promptIO {
	return &promptIO{
		in:  bufio.NewReader(in),
		out: out,
	}
}

func (p *promptIO) ReadLine(prompt string) (string, error) {
	if _, err := fmt.Fprint(p.out, prompt); err != nil {
		return "", err
	}

	line, err := p.in.ReadString('\n')
	if errors.Is(err, io.EOF) && line != "" {
		err = nil
	}
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(line), nil
}

func (p *promptIO) Select(prompt string, options []string) (int, error) {
	if len(options) == 0 {
		return -1, fmt.Errorf("no options available")
	}

	if _, err := fmt.Fprintln(p.out, prompt); err != nil {
		return -1, err
	}
	for index, option := range options {
		if _, err := fmt.Fprintf(p.out, "Enter %d -> %s\n", index, option); err != nil {
			return -1, err
		}
	}

	text, err := p.ReadLine("Enter: ")
	if err != nil {
		return -1, err
	}

	index, err := strconv.Atoi(text)
	if err != nil {
		return -1, err
	}
	if index < 0 || index >= len(options) {
		return -1, fmt.Errorf("invalid selection, possible options are 0-%d", len(options)-1)
	}

	return index, nil
}
