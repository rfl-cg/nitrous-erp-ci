package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/cargaapi"
)

//go:embed semear.sql
var semearSQL string

var bancoTeste = regexp.MustCompile(`^nitrous_(test|e2e)_[a-z0-9_]+$`)

// validarBanco recusa tudo que não seja um banco de teste local: nome `nitrous`, nomes de produção, hosts remotos.
func validarBanco(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("url do banco inválida: %w", err)
	}
	db := strings.TrimPrefix(u.Path, "/")
	if !bancoTeste.MatchString(db) {
		return fmt.Errorf("recusado: o banco %q não é de teste (precisa começar com nitrous_test_ ou nitrous_e2e_)", db)
	}
	host := u.Hostname()
	ok := host == "localhost" || host == "postgres" || host == "host.docker.internal"
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		ok = true
	}
	if !ok {
		return fmt.Errorf("recusado: o servidor %q não é local", host)
	}
	if strings.Contains(strings.ToLower(raw), "prod") || strings.Contains(strings.ToLower(raw), "nitrouserp") {
		return fmt.Errorf("recusado: a URL parece de produção")
	}
	return nil
}

func post(client *http.Client, api, token, path string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", api+"/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("POST %s: %d %v", path, resp.StatusCode, e["detail"])
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func semear(args []string) error {
	fs := flag.NewFlagSet("semear", flag.ExitOnError)
	api := fs.String("api", "http://127.0.0.1:18481", "URL da API de teste (aponta para o mesmo banco)")
	admin := fs.String("admin-url", "", "URL admin do banco de teste (superusuário)")
	ncli := fs.Int("clientes", 20000, "clientes")
	nfor := fs.Int("fornecedores", 500, "fornecedores")
	nitem := fs.Int("produtos", 10000, "produtos")
	nserv := fs.Int("servicos", 500, "serviços")
	nped := fs.Int("pedidos", 200000, "pedidos (60% vendas, 40% orçamentos), 1 a 5 itens cada")
	nlanc := fs.Int("lancamentos", 300000, "lançamentos (a receber vêm das parcelas das vendas concretizadas; o resto é a pagar)")
	nnota := fs.Int("notas", 50000, "notas fiscais (NF-e e NFC-e) sobre vendas concretizadas")
	fs.Parse(args)
	if *admin == "" {
		return fmt.Errorf("informe -admin-url")
	}
	if err := validarBanco(*admin); err != nil {
		return err
	}
	ctx := context.Background()
	client := &http.Client{Timeout: 30 * time.Second}

	// 1) Empresa, loja e a segunda loja pela própria API (a regra de criação continua a do produto).
	var tok struct {
		Access string `json:"access_token"`
	}
	if err := post(client, *api, "", "/auth/cadastro", map[string]string{"empresa": "Carga D09", "loja": "Matriz", "nome": "Dono Carga", "email": cargaapi.EmailCarga, "senha": cargaapi.SenhaCarga}, &tok); err != nil {
		fmt.Println("cadastro:", err, "(segue: a empresa pode já existir)")
	}
	conn, err := pgx.Connect(ctx, *admin)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE users SET email_confirmado = true WHERE email = $1`, cargaapi.EmailCarga); err != nil {
		return err
	}
	var tenant string
	if err := conn.QueryRow(ctx, `SELECT tenant_id::text FROM users WHERE email = $1`, cargaapi.EmailCarga).Scan(&tenant); err != nil {
		return fmt.Errorf("empresa de carga não encontrada: %w", err)
	}
	var existentes, lojas int
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE tenant_id = $1`, tenant).Scan(&existentes)
	if existentes > 1000 {
		fmt.Printf("empresa %s já semeada (%d pessoas); nada a fazer. Apague o banco para semear de novo.\n", tenant, existentes)
		return nil
	}
	_ = conn.QueryRow(ctx, `SELECT count(*) FROM lojas WHERE tenant_id = $1`, tenant).Scan(&lojas)
	if lojas < 2 {
		if tok.Access == "" {
			if err := post(client, *api, "", "/auth/login", map[string]string{"email": cargaapi.EmailCarga, "senha": cargaapi.SenhaCarga}, &tok); err != nil {
				return err
			}
		}
		if err := post(client, *api, tok.Access, "/lojas", map[string]string{"nome": "Filial Carga"}, nil); err != nil {
			return err
		}
	}

	// 2) Volume por SQL em massa (uma conexão: as tabelas temporárias valem entre os blocos).
	rep := strings.NewReplacer("{{T}}", tenant, "{{NCLI}}", fmt.Sprint(*ncli), "{{NFOR}}", fmt.Sprint(*nfor), "{{NITEM}}", fmt.Sprint(*nitem),
		"{{NSERV}}", fmt.Sprint(*nserv), "{{NPED}}", fmt.Sprint(*nped), "{{NLANC}}", fmt.Sprint(*nlanc), "{{NNOTA}}", fmt.Sprint(*nnota))
	inicio := time.Now()
	for _, bloco := range strings.Split(semearSQL+"\n"+cargaapi.ContadoresSQL, "-- ###")[1:] {
		nome, sql, _ := strings.Cut(bloco, "\n")
		t0 := time.Now()
		if _, err := conn.Exec(ctx, rep.Replace(sql)); err != nil {
			return fmt.Errorf("bloco %q: %w", strings.TrimSpace(nome), err)
		}
		fmt.Printf("%-48s %8.1fs\n", strings.TrimSpace(nome), time.Since(t0).Seconds())
	}
	fmt.Printf("semeadura pronta em %.0fs (empresa %s)\n", time.Since(inicio).Seconds(), tenant)
	for _, t := range []string{"pessoas", "itens", "pedidos", "pedido_itens", "pedido_parcelas", "lancamentos", "lancamento_baixas", "notas_fiscais", "nota_itens", "estoque_movimentos"} {
		var n int64
		_ = conn.QueryRow(ctx, `SELECT count(*) FROM `+t).Scan(&n)
		fmt.Printf("  %-20s %d\n", t, n)
	}
	return nil
}
