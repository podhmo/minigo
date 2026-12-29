// Package kindlen declares a constant that depends on a variable.
package kindlen

var table = [...]int{1, 2, 3}

const N = len(table)
