package server

type registry map[string]map[*client]struct{}

func (r registry) add(name string, c *client) {
	clients := r[name]
	if clients == nil {
		clients = make(map[*client]struct{})
		r[name] = clients
	}
	clients[c] = struct{}{}
}

func (r registry) remove(name string, c *client) {
	delete(r[name], c)
	if len(r[name]) == 0 {
		delete(r, name)
	}
}
