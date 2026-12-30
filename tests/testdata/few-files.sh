#!/bin/sh
# Runs the gonn of the test with few files allowed (see startWithFewFiles).
ulimit -n "$TEST_FILES" && exec "$TEST_GONN" "$@"
