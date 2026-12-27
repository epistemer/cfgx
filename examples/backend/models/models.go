// Package models stands in for an app's sqlc-generated models.
package models

// TaskExecutionMode is shaped like the type sqlc generates for an enum.
type TaskExecutionMode string

const (
	TaskExecutionModeSequential TaskExecutionMode = "sequential"
	TaskExecutionModeParallel   TaskExecutionMode = "parallel"
)
