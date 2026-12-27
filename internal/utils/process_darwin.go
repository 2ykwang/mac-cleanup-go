package utils

import "golang.org/x/sys/unix"

func listProcessNames() ([]string, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	names := make([]string, len(procs))
	for i := range procs {
		names[i] = unix.ByteSliceToString(procs[i].Proc.P_comm[:])
	}
	return names, nil
}
