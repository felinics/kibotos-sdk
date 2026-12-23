package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/conformance/internal/harness"
	"github.com/felinics/kibotos-sdk/conformance/internal/record"
)

type names []string

func (n *names) String() string { return strings.Join(*n, ",") }

func (n *names) Set(value string) error {
	*n = append(*n, strings.Split(value, ",")...)
	return nil
}

// report prints what a test run covered and fails when it broke a contract or,
// with --require-all, missed an operation.
func report(arguments []string) error {
	flags := flag.NewFlagSet("conformance report", flag.ExitOnError)
	url := flags.String("url", "", "the control_url of a running server")
	requireAll := flags.Bool("require-all", false, "fail when an operation was not called with success")
	ignoreViolations := flags.Bool("ignore-violations", false, "do not fail because of violations of a contract")
	var allowed names
	flags.Var(&allowed, "allow", "operation that may stay uncovered; repeatable")
	_ = flags.Parse(arguments)
	if *url == "" {
		return errors.New("--url is required")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(strings.TrimSuffix(*url, "/") + "/report")
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	var result harness.Report
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return fmt.Errorf("%s does not look like a control URL: %w", *url, err)
	}
	for _, name := range allowed {
		if !slices.ContainsFunc(result.Operations, func(operation record.Operation) bool { return operation.Name == name }) {
			return fmt.Errorf("--allow %s: there is no such operation", name)
		}
	}
	missing := slices.DeleteFunc(slices.Clone(result.Uncovered), func(name string) bool { return slices.Contains(allowed, name) })
	fmt.Printf("%d of %d operations covered\n", len(result.Operations)-len(result.Uncovered), len(result.Operations))
	for _, operation := range result.Operations {
		if slices.Contains(missing, operation.Name) {
			fmt.Printf("  not covered: %-8s %s\n", operation.Contract, operation.Name)
		}
	}
	for _, violation := range result.Violations {
		fmt.Printf("  violation by the %s: %s %s: %s\n", violation.Side, violation.Contract, violation.Operation, violation.Message)
	}
	var problems []string
	if *requireAll && len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("%d operations are not covered", len(missing)))
	}
	if !*ignoreViolations && len(result.Violations) > 0 {
		problems = append(problems, fmt.Sprintf("%d violations of a contract", len(result.Violations)))
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, ", "))
	}
	return nil
}
