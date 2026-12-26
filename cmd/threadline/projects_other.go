//go:build !darwin

package main

import "context"

func projectChanges(context.Context, string) <-chan bool { return nil }
