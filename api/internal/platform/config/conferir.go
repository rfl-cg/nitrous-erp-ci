package config

import (
	"bufio"
	"os"
	"sort"
	"strings"
)

// Relatorio é o resultado do conferir-config. Só guarda nomes de variável e motivos fixos: nunca um valor.
type Relatorio struct {
	Problemas []string // motivos do Validate (texto fixo, sem valor)
	Ausentes  []string // variáveis [OBRIGATÓRIA] do modelo que não estão preenchidas no arquivo
}

// OK diz se a conferência passou.
func (r Relatorio) OK() bool { return len(r.Problemas) == 0 && len(r.Ausentes) == 0 }

// LerArquivoEnv lê um arquivo de variáveis (CHAVE=valor, com comentários, `export` e aspas) sem tocar no ambiente do processo.
// Não há expansão de $VAR nem escapes com \" dentro das aspas.
func LerArquivoEnv(caminho string) (map[string]string, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		linha := strings.TrimSpace(sc.Text())
		if linha == "" || strings.HasPrefix(linha, "#") {
			continue
		}
		linha = strings.TrimSpace(strings.TrimPrefix(linha, "export "))
		k, v, ok := strings.Cut(linha, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

// ObrigatoriasDoModelo devolve as variáveis atribuídas no modelo (deploy/.env.production.example) sob a legenda
// [OBRIGATÓRIA]. A legenda vale para as atribuições seguintes até outra legenda ([OPCIONAL], [FIXA]).
func ObrigatoriasDoModelo(caminho string) ([]string, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	obrigatoria := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		linha := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(linha, "#") {
			io, ifx, ir := strings.Index(linha, "[OPCIONA"), strings.Index(linha, "[FIXA]"), strings.Index(linha, "[OBRIGAT")
			if ir >= 0 && (io < 0 || ir < io) && (ifx < 0 || ir < ifx) {
				obrigatoria = true
			} else if io >= 0 || ifx >= 0 {
				obrigatoria = false
			}
			continue
		}
		if k, _, ok := strings.Cut(linha, "="); ok && obrigatoria && strings.TrimSpace(k) != "" {
			out = append(out, strings.TrimSpace(k))
		}
	}
	return out, sc.Err()
}

// Conferir roda o mesmo Validate da API sobre as variáveis do arquivo (sem usar o ambiente do processo), com o
// ambiente pedido, e lista as obrigatórias do modelo que faltam. `ambiente` vazio mantém o do arquivo.
func Conferir(vars map[string]string, ambiente string, obrigatorias []string) Relatorio {
	vars = copiar(vars)
	if ambiente != "" {
		vars["NITROUS_ENV"] = ambiente
	}
	// Em produção as URLs do banco são [FIXA]: o .kamal/secrets as monta das três senhas, então o arquivo não as traz.
	// Monta igual (host nitrous-postgres) só para validar; o valor nunca sai daqui.
	montar := map[string][2]string{
		"NITROUS_DATABASE_URL":       {"nitrous_app", "NITROUS_APP_DB_PASSWORD"},
		"NITROUS_DATABASE_ADMIN_URL": {"nitrous", "POSTGRES_PASSWORD"},
		"NITROUS_DATABASE_SYS_URL":   {"nitrous_sys", "NITROUS_SYS_DB_PASSWORD"},
	}
	vars = copiar(vars)
	var ausentes []string
	for url, m := range montar {
		if strings.TrimSpace(vars[url]) != "" {
			continue
		}
		senha := strings.TrimSpace(vars[m[1]])
		if senha == "" {
			ausentes = append(ausentes, m[1]) // falta a senha: o AUSENTE basta, sem um falso «banco de desenvolvimento»
			senha = "ausente"
		}
		vars[url] = "postgres://" + m[0] + ":" + senha + "@nitrous-postgres:5432/nitrous?sslmode=disable"
	}
	cfg := LoadDe(func(k string) string { return vars[k] })
	var r Relatorio
	if err := cfg.Validate(); err != nil {
		for _, l := range strings.Split(err.Error(), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				r.Problemas = append(r.Problemas, l)
			}
		}
		sort.Strings(r.Problemas)
	}
	// senhas do banco que o .kamal/secrets precisa para montar as URLs; sem repetir o que o modelo já cobrou
	sort.Strings(ausentes)
	vistas := map[string]bool{}
	for _, k := range append(ausentes, obrigatorias...) {
		if strings.TrimSpace(vars[k]) == "" && !vistas[k] {
			vistas[k] = true
			r.Ausentes = append(r.Ausentes, k)
		}
	}
	return r
}

func copiar(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
