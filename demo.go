package main

import (
	"fmt"
	"time"
)

// --demo: fabricated hosts and results (README screenshot, trying the look without a config).
const demoConfig = `
hosts:
  - ssh: web1
    label: VM1 - WEB
    services: [nginx, php-fpm]
    ports: [HTTP:80, HTTPS:443]
  - ssh: app1
    label: VM2 - APP
    services: [docker]
    containers: [shop, worker, redis]
    db: mariadb
    fs: 85
    backup: borgmatic
    ports:
      - Shop:8080
      - {name: Api, port: 6701, address: 192.0.2.7, from: proxy1}
  - ssh: db1
    label: VM3 - DB
    services: [postgresql]
    backup: borgmatic
    ports: [Postgres:5432]
  - ssh: proxy1
    label: VM4 - PROXY
    services: [caddy, adguardhome]
    ports: [DNS:53]
  - ssh: vps1
    label: VPS1 - EDGE
    services: [nginx, wireguard]
    db: mariadb
    ports: [HTTPS:443, WireGuard:51820]
http:
  - name: shop.example.com
    url: https://shop.example.com/
  - name: api.example.com/healthz
    url: https://api.example.com/healthz
  - name: wiki
    url: http://192.0.2.7:8082/
    from: proxy1
`

func demoState() *State {
	v, err := yamlParse(demoConfig)
	if err != nil {
		panic(err)
	}
	c, err := decodeConfig(v)
	if err != nil {
		panic(err)
	}
	st := newState(c)
	st.start = time.Now().Add(-2 * time.Second)
	now := time.Now().Unix()
	ago := func(h float64) int64 { return now - int64(h*3600) }
	out := []string{
		"UP\nSVC nginx active\nSVC php-fpm active\nMEM 712 1980\nFS 41 /\nFS 22 /var/www\n",
		fmt.Sprintf("UP\nNOW %d\nSVC docker active\nDB active ok\nMEM 3120 3900\nFS 87 /dimg\nFS 35 /\nCT shop running healthy\nCT worker running none\nCT redis restarting none\nBK %d\n", now, ago(7)),
		fmt.Sprintf("UP\nNOW %d\nSVC postgresql active\nMEM 2650 7820\nFS 58 /db\nBK %d\n", now, ago(31)),
		"UP\nSVC caddy active\nSVC adguardhome active\nMEM 101 232\nFS 21 /\nPORT p1_1 ok\nHTTP h2 200\n",
		"UP\nSVC nginx active\nSVC wireguard active\nDB active ok\nMEM 1310 1707\nFS 64 /\n",
	}
	for i, h := range c.Hosts {
		st.applyHost(i, h, out[i])
	}
	for i, h := range c.Hosts {
		for j := range h.Ports {
			st.set(fmt.Sprintf("port_%d_%d", i, j), OK, "Reachable", 0)
		}
	}
	st.set("http_0", OK, "HTTP 200 · cert 63 d", 0)
	st.set("http_1", Warn, "HTTP 200 · cert 9 d", 0)
	return st
}
