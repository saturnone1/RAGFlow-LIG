"""Cache content-hashed Vite assets without caching the application entrypoint."""


def configure_assets(configuration: str) -> str:
    locations = """
    location = /mcp {
        proxy_pass http://127.0.0.1:9382/mcp;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_read_timeout 86400s;
    }
    location ^~ /assets/ {
        try_files $uri =404;
        expires 1y;
        add_header Cache-Control "public, immutable";
    }
    location = /index.html {
        add_header Cache-Control "no-store" always;
    }
"""
    if configuration.count("    location / {") != 1:
        raise ValueError("Unsupported nginx asset configuration")
    return configuration.replace("gzip_comp_level 9;", "gzip_comp_level 4;").replace("    location / {", locations + "\n    location / {", 1)
