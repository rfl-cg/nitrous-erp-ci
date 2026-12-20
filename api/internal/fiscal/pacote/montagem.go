package pacote

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/planilha"
)

// Linha do resumo (CSV): um documento do pacote.
type linhaResumo struct {
	Tipo      string // "NF-e", "NFC-e", "NFS-e", "NF-e recebida", "Evento NF-e: cancelamento"…
	Loja      LojaPacote
	Serie     string
	Numero    string
	Emissao   time.Time
	Situacao  string
	Chave     string
	Protocolo string
	Parte     string // destinatário, tomador ou fornecedor
	Doc       string
	Valor     string
	Arquivo   string
}

// Totais do resumo em PDF.
type totaisResumo struct {
	emitidas                             map[string]*totalTipo // por «NF-e», «NFC-e», «NFS-e»
	recebidas                            totalTipo
	cancelamentos, cartas, inutilizacoes int
}

type totalTipo struct {
	autorizadas, canceladas, denegadas int
	valor                              decimal.Decimal // valor das autorizadas
}

type montagem struct {
	zip     *zip.Writer
	lim     *limitado
	todos   bool   // sem filtro de mês: todos os períodos (a exportação de todos os dados da empresa, EXP-01)
	prefixo string // pasta dentro do ZIP onde ficam os arquivos (vazio no pacote do contador)
	nomes   map[string]bool
	linhas  []linhaResumo
	tot     totaisResumo
	lojas   map[uuid.UUID]LojaPacote
	qtdXML  int
	qtdEv   int
	feitos  int
	avancar func(feitos int)
}

// limitado escreve no arquivo temporário do ZIP e recusa passar do limite: o ZIP nunca fica inteiro na memória.
type limitado struct {
	w io.Writer
	n int64
}

func (l *limitado) Write(p []byte) (int, error) {
	if l.n+int64(len(p)) > maxBytesZIP {
		return 0, apperr.InvalidMsg("O pacote ficou grande demais: escolha menos lojas ou menos tipos de nota.")
	}
	n, err := l.w.Write(p)
	l.n += int64(n)
	return n, err
}

func novaMontagem(w io.Writer, lojas []LojaPacote, avancar func(int)) *montagem {
	lim := &limitado{w: w}
	return novaMontagemZip(zip.NewWriter(lim), lim, lojas, avancar)
}

func novaMontagemZip(zw *zip.Writer, lim *limitado, lojas []LojaPacote, avancar func(int)) *montagem {
	m := &montagem{zip: zw, lim: lim, nomes: map[string]bool{}, lojas: map[uuid.UUID]LojaPacote{}, avancar: avancar}
	m.tot.emitidas = map[string]*totalTipo{"NF-e": {}, "NFC-e": {}, "NFS-e": {}}
	for _, l := range lojas {
		m.lojas[l.ID] = l
	}
	return m
}

var naoSeguro = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// arquivo grava um arquivo no ZIP; nome repetido ganha um sufixo.
func (m *montagem) arquivo(pasta, nome string, dados []byte) (string, error) {
	nome = naoSeguro.ReplaceAllString(nome, "_")
	if nome == "" {
		nome = "documento"
	}
	caminho := m.prefixo + pasta + "/" + nome
	for i := 2; m.nomes[caminho]; i++ {
		caminho = fmt.Sprintf("%s%s/%s-%d", m.prefixo, pasta, nome, i)
	}
	m.nomes[caminho] = true
	return m.gravar(caminho+".xml", dados)
}

func (m *montagem) gravar(caminho string, dados []byte) (string, error) {
	w, err := m.zip.CreateHeader(&zip.FileHeader{Name: caminho, Method: zip.Deflate, Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		return "", err
	}
	if _, err := w.Write(dados); err != nil {
		return "", err
	}
	return caminho, nil
}

func (m *montagem) passo() {
	m.feitos++
	if m.avancar != nil && m.feitos%25 == 0 {
		m.avancar(m.feitos)
	}
}

// periodo restringe a coluna ao mês de $mes; na montagem «todos» não restringe (mas mantém o parâmetro em uso).
func (m *montagem) periodo(col, mes string) string {
	if m.todos {
		return "(" + mes + "::date IS NOT NULL)"
	}
	return noMes(col, mes)
}

func nomeXML(chave string, serie, numero string) string {
	if chave != "" {
		return chave
	}
	return serie + "-" + numero
}

func situacaoNota(status string) string {
	switch status {
	case "autorizada", "aprovada":
		return "Autorizada"
	case "cancelada":
		return "Cancelada"
	case "denegada":
		return "Denegada"
	}
	return status
}

func (t *totalTipo) somar(status, valor string) {
	switch status {
	case "autorizada", "aprovada":
		t.autorizadas++
		t.valor = t.valor.Add(num.DecOuZero(valor))
	case "cancelada":
		t.canceladas++
	case "denegada":
		t.denegadas++
	}
}

// montar lê os XML do mês e das lojas, na ordem do pacote, e os põe no ZIP. Cada etapa roda na própria transação (run):
// nenhuma conexão fica presa durante a montagem inteira.
func (m *montagem) montar(ctx context.Context, run func(func(pgx.Tx) error) error, mes time.Time, ids []uuid.UUID, c Conteudo) error {
	dia1 := mes.Format("2006-01-02")
	if modelos := c.modelos(); len(modelos) > 0 {
		for _, etapa := range []func(context.Context, pgx.Tx, string, []uuid.UUID, []int16) error{m.nfes, m.eventosNFe, m.inutilizacoes} {
			if err := run(func(tx pgx.Tx) error { return etapa(ctx, tx, dia1, ids, modelos) }); err != nil {
				return err
			}
		}
	}
	if c.NFSe {
		for _, etapa := range []func(context.Context, pgx.Tx, string, []uuid.UUID) error{m.nfses, m.eventosNFSe} {
			if err := run(func(tx pgx.Tx) error { return etapa(ctx, tx, dia1, ids) }); err != nil {
				return err
			}
		}
	}
	if c.Recebidas {
		return run(func(tx pgx.Tx) error { return m.recebidas(ctx, tx, dia1, ids) })
	}
	return nil
}

func pastaNFe(modelo int16) (pasta, tipo string) {
	if modelo == 65 {
		return "nfce-emitidas", "NFC-e"
	}
	return "nfe-emitidas", "NF-e"
}

func (m *montagem) nfes(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID, modelos []int16) error {
	rows, err := tx.Query(ctx, `SELECT n.modelo, n.loja_id, n.serie::text, n.numero::text, n.status, coalesce(n.chave,''), coalesce(n.protocolo,''), n.emissao, n.total::text,
			coalesce(n.destinatario->>'nome',''), coalesce(n.destinatario->>'documento',''), n.xml
		FROM notas_fiscais n WHERE n.deleted_at IS NULL AND n.loja_id = ANY($1) AND n.modelo = ANY($2) AND `+nfeEmitida+` AND `+m.periodo("n.emissao", "$3")+`
		ORDER BY n.modelo, n.serie, n.numero`, ids, modelos, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var modelo int16
		var loja uuid.UUID
		var serie, numero, status, chave, prot, total, nome, doc, xml string
		var emissao time.Time
		if err := rows.Scan(&modelo, &loja, &serie, &numero, &status, &chave, &prot, &emissao, &total, &nome, &doc, &xml); err != nil {
			return err
		}
		pasta, tipo := pastaNFe(modelo)
		caminho, err := m.arquivo(pasta, nomeXML(chave, serie, numero), []byte(xml))
		if err != nil {
			return err
		}
		m.qtdXML++
		m.tot.emitidas[tipo].somar(status, total)
		m.linhas = append(m.linhas, linhaResumo{Tipo: tipo, Loja: m.lojas[loja], Serie: serie, Numero: numero, Emissao: emissao, Situacao: situacaoNota(status), Chave: chave, Protocolo: prot, Parte: nome, Doc: doc, Valor: total, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

func (m *montagem) eventosNFe(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID, modelos []int16) error {
	rows, err := tx.Query(ctx, `SELECT n.modelo, n.loja_id, n.serie::text, n.numero::text, coalesce(n.chave,''), e.tipo, e.sequencia, e.protocolo, e.created_at, e.xml
		FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id
		WHERE `+eventoNFe+` AND n.loja_id = ANY($1) AND n.modelo = ANY($2) AND (`+m.periodo("n.emissao", "$3")+` OR `+m.periodo("e.created_at", "$3")+`)
		ORDER BY n.modelo, n.numero, e.created_at`, ids, modelos, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var modelo int16
		var loja uuid.UUID
		var serie, numero, chave, tipoEv, prot, xml string
		var seq int
		var quando time.Time
		if err := rows.Scan(&modelo, &loja, &serie, &numero, &chave, &tipoEv, &seq, &prot, &quando, &xml); err != nil {
			return err
		}
		_, tipo := pastaNFe(modelo)
		rotulo := map[string]string{"cancelamento": "cancelamento", "cancelamento_substituicao": "cancelamento por substituição", "carta_correcao": "carta de correção", "vinculo_pagamento": "vínculo de pagamento", "cancelamento_vinculo": "cancelamento de vínculo de pagamento"}[tipoEv]
		if rotulo == "" {
			rotulo = tipoEv
		}
		caminho, err := m.arquivo("eventos", fmt.Sprintf("%s-%s-%02d", nomeXML(chave, serie, numero), strings.ReplaceAll(tipoEv, "_", "-"), seq), []byte(xml))
		if err != nil {
			return err
		}
		m.qtdEv++
		if tipoEv == "carta_correcao" {
			m.tot.cartas++
		} else if tipoEv == "cancelamento" || tipoEv == "cancelamento_substituicao" {
			m.tot.cancelamentos++
		}
		m.linhas = append(m.linhas, linhaResumo{Tipo: "Evento " + tipo + ": " + rotulo, Loja: m.lojas[loja], Serie: serie, Numero: numero, Emissao: quando, Situacao: "Registrado", Chave: chave, Protocolo: prot, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

func (m *montagem) inutilizacoes(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID, modelos []int16) error {
	rows, err := tx.Query(ctx, `SELECT i.modelo, i.loja_id, i.serie::text, i.numero_inicial, i.numero_final, i.protocolo, i.created_at, i.xml
		FROM fiscal_inutilizacoes i WHERE i.status = 'homologada' AND coalesce(i.xml,'') <> '' AND NOT i.simulado AND i.loja_id = ANY($1) AND i.modelo = ANY($2) AND `+m.periodo("i.created_at", "$3")+`
		ORDER BY i.modelo, i.serie, i.numero_inicial`, ids, modelos, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var modelo int16
		var loja uuid.UUID
		var serie, prot, xml string
		var ini, fim int64
		var quando time.Time
		if err := rows.Scan(&modelo, &loja, &serie, &ini, &fim, &prot, &quando, &xml); err != nil {
			return err
		}
		_, tipo := pastaNFe(modelo)
		caminho, err := m.arquivo("inutilizacoes", fmt.Sprintf("inutilizacao-%d-%s-%d-%d", modelo, serie, ini, fim), []byte(xml))
		if err != nil {
			return err
		}
		m.qtdEv++
		m.tot.inutilizacoes++
		num := fmt.Sprint(ini)
		if fim != ini {
			num = fmt.Sprintf("%d a %d", ini, fim)
		}
		m.linhas = append(m.linhas, linhaResumo{Tipo: "Evento " + tipo + ": inutilização", Loja: m.lojas[loja], Serie: serie, Numero: num, Emissao: quando, Situacao: "Homologada", Protocolo: prot, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

func (m *montagem) nfses(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT n.loja_id, n.serie::text, coalesce(nullif(n.numero_nfse,''), n.numero::text), n.status, coalesce(n.chave,''), coalesce(n.codigo_verificacao,''), n.emissao, n.valor_servicos::text,
			coalesce(n.tomador->>'nome',''), coalesce(n.tomador->>'documento',''), n.xml
		FROM notas_servico n WHERE n.deleted_at IS NULL AND n.loja_id = ANY($1) AND `+nfseEmitida+` AND `+m.periodo("n.emissao", "$2")+`
		ORDER BY n.serie, n.numero`, ids, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var loja uuid.UUID
		var serie, numero, status, chave, ver, valor, nome, doc, xml string
		var emissao time.Time
		if err := rows.Scan(&loja, &serie, &numero, &status, &chave, &ver, &emissao, &valor, &nome, &doc, &xml); err != nil {
			return err
		}
		caminho, err := m.arquivo("nfse-emitidas", nomeXML(chave, serie, numero), []byte(xml))
		if err != nil {
			return err
		}
		m.qtdXML++
		m.tot.emitidas["NFS-e"].somar(status, valor)
		m.linhas = append(m.linhas, linhaResumo{Tipo: "NFS-e", Loja: m.lojas[loja], Serie: serie, Numero: numero, Emissao: emissao, Situacao: situacaoNota(status), Chave: chave, Protocolo: ver, Parte: nome, Doc: doc, Valor: valor, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

func (m *montagem) eventosNFSe(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT n.loja_id, n.serie::text, coalesce(nullif(n.numero_nfse,''), n.numero::text), coalesce(n.chave,''), coalesce(n.cancelada_em, n.emissao), n.xml_evento
		FROM notas_servico n WHERE n.deleted_at IS NULL AND n.status = 'cancelada' AND coalesce(n.xml_evento,'') <> '' AND n.ambiente = 1 AND NOT n.simulada AND n.loja_id = ANY($1)
		AND (`+m.periodo("n.emissao", "$2")+` OR `+m.periodo("coalesce(n.cancelada_em, n.emissao)", "$2")+`) ORDER BY n.serie, n.numero`, ids, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var loja uuid.UUID
		var serie, numero, chave, xml string
		var quando time.Time
		if err := rows.Scan(&loja, &serie, &numero, &chave, &quando, &xml); err != nil {
			return err
		}
		caminho, err := m.arquivo("eventos", nomeXML(chave, serie, numero)+"-cancelamento", []byte(xml))
		if err != nil {
			return err
		}
		m.qtdEv++
		m.tot.cancelamentos++
		m.linhas = append(m.linhas, linhaResumo{Tipo: "Evento NFS-e: cancelamento", Loja: m.lojas[loja], Serie: serie, Numero: numero, Emissao: quando, Situacao: "Registrado", Chave: chave, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

func (m *montagem) recebidas(ctx context.Context, tx pgx.Tx, dia1 string, ids []uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT c.loja_id, c.chave, c.serie, c.numero, c.emissao::timestamptz, c.valor_total::text, c.fornecedor_nome, c.fornecedor_documento, c.xml
		FROM notas_compras c WHERE c.deleted_at IS NULL AND c.loja_id = ANY($1) AND `+recebidaXML+` AND `+m.periodo("c.created_at", "$2")+` ORDER BY c.emissao, c.numero`, ids, dia1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var loja uuid.UUID
		var chave, serie, numero, valor, nome, doc, xml string
		var emissao time.Time
		if err := rows.Scan(&loja, &chave, &serie, &numero, &emissao, &valor, &nome, &doc, &xml); err != nil {
			return err
		}
		caminho, err := m.arquivo("nfe-recebidas", nomeXML(chave, serie, numero), []byte(xml))
		if err != nil {
			return err
		}
		m.qtdXML++
		m.tot.recebidas.autorizadas++
		m.tot.recebidas.valor = m.tot.recebidas.valor.Add(num.DecOuZero(valor))
		m.linhas = append(m.linhas, linhaResumo{Tipo: "NF-e recebida", Loja: m.lojas[loja], Serie: serie, Numero: numero, Emissao: emissao, Situacao: "Recebida", Chave: chave, Parte: nome, Doc: doc, Valor: valor, Arquivo: caminho})
		m.passo()
	}
	return rows.Err()
}

var cabecalhoCSV = []string{"Tipo", "Loja", "CNPJ da loja", "Série", "Número", "Data", "Situação", "Chave de acesso", "Protocolo", "Destinatário, tomador ou fornecedor", "CPF/CNPJ", "Valor", "Arquivo no ZIP"}

func (m *montagem) csv() ([]byte, error) {
	linhas := make([][]string, len(m.linhas))
	for i, l := range m.linhas {
		linhas[i] = []string{l.Tipo, l.Loja.Nome, l.Loja.CNPJ, l.Serie, l.Numero, br.DataHoraBREm(l.Emissao), l.Situacao, l.Chave, l.Protocolo, l.Parte, l.Doc, virgula(l.Valor), l.Arquivo}
	}
	return planilha.ToCSV(cabecalhoCSV, linhas)
}

func virgula(v string) string { return br.Virgula(v) }
