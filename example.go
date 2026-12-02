package main

// exampleConfig is printed by --example. Fictional names and documentation addresses only.
const exampleConfig = `# platform_state — konfiguracja (YAML, podzbiór: mapy, listy, [a, b], {a: 1}, komentarze #)
# Domyślna ścieżka: ~/.config/platform-state/config.yml  (albo -c plik, albo $PLATFORM_STATE_CONFIG)

title: INFRASTRUCTURE DASHBOARD
ssh_timeout: 5        # s, nawiązanie połączenia SSH
tcp_timeout: 3        # s, test portu
http_timeout: 8       # s, zapytanie HTTP

thresholds:
  fs: 90              # % zajętości dysku = ostrzeżenie (host może nadpisać kluczem fs)
  mem: 90             # % RAM = ostrzeżenie
  cert_days: 14       # certyfikat TLS ważny krócej = ostrzeżenie

# Hosty w kolejności wyświetlania. Na każdy host jedno połączenie SSH (BatchMode, klucz z ~/.ssh/config).
hosts:
  - ssh: proxy1                 # alias z ~/.ssh/config albo user@adres
    label: VM1 - PROXY
    services: [caddy]           # systemd albo OpenRC
    ports:
      - DNS:53                  # Nazwa:port, sprawdzany z tego komputera na adres hosta

  - ssh: app1
    label: VM2 - APP
    services: [docker]
    containers: [web, worker]   # docker albo podman: running (+ healthy, jeśli jest healthcheck)
    db: mariadb                 # usługa bazy + mysqladmin ping
    # db_cmd: mysqladmin --socket=/db/mysql.sock ping   # gdy gniazdo nie jest w domyślnym miejscu
    fs: 85
    backup: borgmatic           # wiek ostatniego archiwum (sudo -n borgmatic list --last 1); domyślnie max 26h
    # backup: {kind: file, path: /var/backups/.last-ok, max_age: 2d}   # albo czas modyfikacji pliku-znacznika
    ports:
      - Web:8080
      - name: Api               # port dostępny tylko z sieci wewnętrznej:
        port: 6701
        address: 192.0.2.7      #   sprawdzany na tym adresie
        from: proxy1            #   z hosta proxy1 (przez jego sesję SSH), a nie z tego komputera

# Strony: kod odpowiedzi (domyślnie 200) i — dla https — ważność certyfikatu.
http:
  - name: app
    url: https://app.example.com/
    expect: [200, 301]
  - url: http://intranet.example.com/healthz
    from: proxy1                # zapytanie z hosta proxy1 (curl albo wget na tym hoście)
`
