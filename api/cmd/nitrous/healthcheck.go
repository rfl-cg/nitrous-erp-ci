package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// healthcheck consulta o /healthz do próprio servidor. Existe para o HEALTHCHECK da imagem,
// que não traz curl nem wget: `nitrous healthcheck` sai com 0 se a API responde e com 1 se não.
func healthcheck(ctx context.Context, httpAddr string) error {
	host, porta := "127.0.0.1", httpAddr
	if i := strings.LastIndex(httpAddr, ":"); i >= 0 {
		if h := httpAddr[:i]; h != "" && h != "0.0.0.0" && h != "[::]" {
			host = h
		}
		porta = httpAddr[i+1:]
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+":"+porta+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz respondeu %d", resp.StatusCode)
	}
	return nil
}
