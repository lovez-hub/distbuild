package build

type Job struct {
	ID ID

	Name string

	Inputs []string

	Deps []ID

	Cmds []Cmd
}

type Cmd struct {
	Exec []string

	Environ []string

	WorkingDirectory string

	CatTemplate string

	CatOutput string
}

type Graph struct {
	SourceFiles map[ID]string

	Jobs []Job
}
