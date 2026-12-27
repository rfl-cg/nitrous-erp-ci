package contabilidade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/token"
)

// Geracao é um arquivo gerado para o contador (exportação contábil ou SPED), com o que a checagem achou.
type ContabGeracao struct {
	ID            uuid.UUID            `json:"id"`
	Tipo          string               `json:"tipo" enum:"exportacao_generica,sped_icms_ipi,sped_contribuicoes,exportacao_dominio,exportacao_alterdata,mapeamento_plano"`
	Competencia   string               `json:"competencia"`
	LojaID        *uuid.UUID           `json:"loja_id"`
	VersaoLeiaute string               `json:"versao_leiaute"`
	NomeArquivo   string               `json:"nome_arquivo"`
	Gerado        bool                 `json:"gerado" doc:"Falso quando pendências bloquearam o arquivo"`
	SHA256        string               `json:"sha256"`
	Bytes         int64                `json:"bytes"`
	Pendencias    []sped.PendenciaSPED `json:"pendencias"`
	Bloqueantes   int                  `json:"bloqueantes"`
	Avisos        int                  `json:"avisos"`
	Resumo        map[string]any       `json:"resumo"`
	AtorNome      string               `json:"ator_nome"`
	ValidadoPVA   bool                 `json:"validado_pva"`
	Recibo        string               `json:"recibo"`
	CriadoEm      time.Time            `json:"criado_em"`
}

const colunasGeracao = `id, tipo, to_char(competencia, 'YYYY-MM'), loja_id, versao_leiaute, nome_arquivo, arquivo <> '', sha256, bytes, pendencias, resumo, ator_nome, validado_pva, recibo, created_at`

func lerGeracao(row pgx.Row) (ContabGeracao, error) {
	var g ContabGeracao
	var pend, res []byte
	err := row.Scan(&g.ID, &g.Tipo, &g.Competencia, &g.LojaID, &g.VersaoLeiaute, &g.NomeArquivo, &g.Gerado, &g.SHA256, &g.Bytes, &pend, &res, &g.AtorNome, &g.ValidadoPVA, &g.Recibo, &g.CriadoEm)
	g.Pendencias, g.Resumo = []sped.PendenciaSPED{}, map[string]any{}
	if err == nil {
		if err = db.DecodificarJSON(pend, &g.Pendencias, "contab_geracoes.pendencias"); err == nil {
			err = db.DecodificarJSON(res, &g.Resumo, "contab_geracoes.resumo")
		}
	}
	for _, p := range g.Pendencias {
		if p.Gravidade == sped.Bloqueante {
			g.Bloqueantes++
		} else {
			g.Avisos++
		}
	}
	return g, err
}

func listarGeracoes(ctx context.Context, tx pgx.Tx, mes time.Time) ([]ContabGeracao, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasGeracao+` FROM contab_geracoes WHERE competencia = $1::date ORDER BY created_at DESC LIMIT 20`, mes.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContabGeracao, error) { return lerGeracao(r) })
	if out == nil {
		out = []ContabGeracao{}
	}
	return out, err
}

func (s *Service) dadosDoContador(ctx context.Context, id uuid.UUID) (contadorDados, error) {
	var c contadorDados
	err := s.db.Sys.QueryRow(ctx, `SELECT nome, cpf, crc, cnpj_escritorio, telefone, email FROM contador_contas WHERE id = $1`, id).Scan(&c.nome, &c.cpf, &c.crc, &c.cnpj, &c.fone, &c.email)
	return c, err
}

// ---------- SPED EFD ICMS/IPI ----------

// ChecarSPED roda as checagens (e a apuração) sem guardar arquivo algum: o contador vê o que falta antes de gerar.
func (s *Service) ChecarSPED(ctx context.Context, in ContabParamsSPED) (ContabGeracao, error) {
	return s.sped(ctx, in, false)
}

// GerarSPED monta o arquivo da EFD ICMS/IPI da loja e do mês. Pendências bloqueantes impedem o arquivo (fica o registro com elas);
// sem elas, o arquivo vai ao armazenamento com o hash e a versão do leiaute. O Nitrous nunca transmite.
func (s *Service) GerarSPED(ctx context.Context, in ContabParamsSPED) (ContabGeracao, error) {
	return s.sped(ctx, in, true)
}

// dispensadaDeEFD recusa a geração para a loja do Simples Nacional (CRT 1) dispensada da EFD ICMS/IPI: o ICMS vai no DAS (Protocolo ICMS 03/2011,
// cláusula segunda; RICMS-BA art. 248, redação do Decreto 22.522/2023, DOE 30/12/2023). A chave fiscal_lojas.efd_obrigatoria religa para quem a UF ou o fisco exigir.
func (s *Service) dispensadaDeEFD(ctx context.Context, loja uuid.UUID) error {
	var crt int16
	var obrigatoria bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT coalesce(f.crt, 0), coalesce(f.efd_obrigatoria, false) FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, loja).Scan(&crt, &obrigatoria)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
		return err
	})
	if err != nil {
		return err
	}
	if sped.DispensadaDeEFD(int(crt), obrigatoria) {
		return apperr.Conflict("A loja é optante pelo Simples Nacional e está dispensada da EFD ICMS/IPI: o ICMS é recolhido no DAS. Se a UF ou o fisco exigir o arquivo, ative «EFD obrigatória» em Fiscal › Impostos e certificado › Configurações.")
	}
	return nil
}

func (s *Service) sped(ctx context.Context, in ContabParamsSPED, gravar bool) (ContabGeracao, error) {
	return gerarArquivoSPED(ctx, s, s.especificacaoEFD(in), gravar)
}

// especificacaoEFD é o que a EFD ICMS/IPI tem de seu no roteiro de gerar_sped.go: o escopo é uma loja (uma inscrição estadual) e o
// E116 só se sabe depois de apurar.
func (s *Service) especificacaoEFD(in ContabParamsSPED) especificacaoSPED {
	return especificacaoSPED{
		tipo: "sped_icms_ipi", nomeArquivo: "EFD_ICMS_IPI", auditoria: "sped_gerado", competencia: in.Competencia, lojaID: &in.LojaID,
		msgNotas: "Para o SPED a empresa precisa liberar também a leitura das notas fiscais.",
		versao:   sped.VersaoLeiaute,
		auditar:  auditoriaEFD(in),
		preparar: func(ctx context.Context) error { return s.dispensadaDeEFD(ctx, in.LojaID) },
		coletar: func(ctx context.Context, tx pgx.Tx, mes time.Time, ct contadorDados) (parteSPED, error) {
			col, err := s.coletar(ctx, tx, mes, in, ct)
			if err != nil {
				return parteSPED{}, err
			}
			return parteEFD(col), nil
		},
	}
}

// parteEFD valida o que a coleta trouxe e devolve o que o roteiro precisa; o arquivo só se gera na hora de usá-lo.
func parteEFD(col coletado) parteSPED {
	return parteSPED{
		pendencias: append(sped.Validar(col.entrada), col.pendentes...), documentos: len(col.entrada.Docs), cnpj: col.cnpj,
		gerar: func() arquivoSPED {
			r := sped.Gerar(col.entrada)
			a := arquivoSPED{Conteudo: r.Conteudo, SHA256: r.SHA256, Linhas: len(r.Linhas), Contagem: r.Contagem, Resumo: map[string]any{
				"icms_debitos": r.Apuracao.Debitos.StringFixed(2), "icms_creditos": r.Apuracao.Creditos.StringFixed(2), "icms_recolher": r.Apuracao.ICMSRecolher.StringFixed(2), "fecep": r.Apuracao.FECEP.StringFixed(2),
				"saldo_credor_anterior": r.Apuracao.SaldoCredorAnterior.StringFixed(2), "saldo_credor_transportar": r.Apuracao.SaldoCredorTransportar.StringFixed(2),
			}}
			// E116: com imposto a recolher, o código da receita e o vencimento são obrigatórios e não saem das notas
			if r.Apuracao.ICMSRecolher.IsPositive() && (col.entrada.ICMS.CodReceita == "" || col.entrada.ICMS.Vencimento.IsZero()) {
				a.Extra = append(a.Extra, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "e116", Texto: fmt.Sprintf("Há ICMS a recolher (R$ %s): informe o código da receita (COD_REC) e o vencimento da guia do ICMS.", sped.Val(r.Apuracao.ICMSRecolher))})
			}
			if col.entrada.DifalST != nil {
				// mesmo vazio: é o que diz ao mês seguinte que este foi apurado
				a.Resumo["difal_st"] = resumoDasUFs(r.UFs)
				a.Extra = append(a.Extra, sped.PendenciasDasGuias(r.UFs)...)
			}
			return a
		},
	}
}

type ContabValidacaoInput struct {
	Validado bool   `json:"validado" doc:"O contador validou o arquivo no PVA"`
	Recibo   string `json:"recibo,omitempty" required:"false" maxLength:"60" doc:"Número do recibo de entrega (opcional)"`
}

// MarcarValidado registra que o contador validou o arquivo no PVA (e o recibo, se houver). É só um registro: o Nitrous não transmite.
func (s *Service) MarcarValidado(ctx context.Context, id uuid.UUID, in ContabValidacaoInput) (ContabGeracao, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return ContabGeracao{}, err
	}
	var g ContabGeracao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE contab_geracoes SET validado_pva = $2, recibo = $3 WHERE id = $1 AND tipo IN ('sped_icms_ipi', 'sped_contribuicoes')`, id, in.Validado, strings.TrimSpace(in.Recibo))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Arquivo")
		}
		if err := audit.Log(ctx, tx, "contab_geracao", id, "sped_validado_pva", map[string]any{"validado": in.Validado}); err != nil {
			return err
		}
		g, err = lerGeracao(tx.QueryRow(ctx, `SELECT `+colunasGeracao+` FROM contab_geracoes WHERE id = $1`, id))
		return err
	})
	return g, err
}

// ListarGeracoes devolve os arquivos já gerados na competência.
func (s *Service) ListarGeracoes(ctx context.Context, competencia string) ([]ContabGeracao, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return nil, err
	}
	mes, err := s.mesDe(competencia)
	if err != nil {
		return nil, err
	}
	var out []ContabGeracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = listarGeracoes(ctx, tx, mes)
		return err
	})
	return out, err
}

// Arquivo é o conteúdo de uma geração para baixar.
type Arquivo struct {
	Nome     string
	Tipo     string
	Conteudo []byte
}

// BaixarGeracao devolve o arquivo (a auditoria da empresa registra o download).
func (s *Service) BaixarGeracao(ctx context.Context, id uuid.UUID) (Arquivo, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return Arquivo{}, err
	}
	var nome, chave, tipo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT nome_arquivo, arquivo, tipo FROM contab_geracoes WHERE id = $1`, id).Scan(&nome, &chave, &tipo)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo")
		}
		if err != nil {
			return err
		}
		if chave == "" {
			return apperr.Conflict("Este arquivo não foi gerado: corrija as pendências e gere novamente.")
		}
		return audit.Log(ctx, tx, "contab_geracao", id, "arquivo_baixado", map[string]any{"arquivo": nome})
	})
	if err != nil {
		return Arquivo{}, err
	}
	b, err := s.st.Get(ctx, chave)
	if err != nil {
		return Arquivo{}, apperr.Conflict("O arquivo não está mais armazenado. Gere novamente.")
	}
	ct := "text/plain; charset=iso-8859-1"
	switch {
	case strings.HasSuffix(nome, ".csv"):
		ct = "text/csv; charset=utf-8"
	case tipo == "exportacao_dominio" || tipo == "exportacao_alterdata": // CON-07: Windows-1252 (as aspas e os travessões não existem no ISO-8859-1)
		ct = "text/plain; charset=windows-1252"
	}
	return Arquivo{Nome: nome, Tipo: ct, Conteudo: b}, nil
}

// ---------- Exportação contábil genérica (CT-03) ----------

type ContabExportacaoInput struct {
	Competencia string `json:"competencia" pattern:"^\\d{4}-\\d{2}$" jsonschema:"AAAA-MM"`
}

// Contas de apoio do layout genérico enquanto não há o de-para com o plano do contador (CT-06, fase 2). O contador troca pelos códigos dele.
const (
	contaClientes   = "Clientes"
	contaReceita    = "Receita de vendas"
	contaCompras    = "Estoque (compras)"
	contaFornecedor = "Fornecedores"
)

// ExportarGenerico gera o CSV de lançamentos do mês: data; conta débito; conta crédito; valor; histórico; documento; origem. Entram as baixas
// do financeiro (débito e crédito pelo plano de contas e pela conta bancária) e as notas autorizadas e recebidas (contas de apoio). Não
// escritura razão: o sistema do contador é quem faz a contabilidade.
func (s *Service) ExportarGenerico(ctx context.Context, in ContabExportacaoInput) (ContabGeracao, error) {
	p, err := contadorEmpresa(ctx, EscArquivos)
	if err != nil {
		return ContabGeracao{}, err
	}
	if err := perms.Require(ctx, "financeiro.pagar.ver|financeiro.receber.ver|fiscal.notas.ver"); err != nil {
		return ContabGeracao{}, apperr.Forbidden("A empresa não liberou leitura do financeiro nem das notas.")
	}
	mes, err := s.mesDe(in.Competencia)
	if err != nil {
		return ContabGeracao{}, err
	}
	var g ContabGeracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var buf bytes.Buffer
		w := planilha.EscritorCSV(&buf) // com BOM: o Excel abre em UTF-8
		lancs, semMapa, err := coletarLancamentos(ctx, tx, filtroLanc{Ini: mes, Fim: mes.AddDate(0, 1, 0)})
		if err != nil {
			return err
		}
		_ = w.Write([]string{"data", "conta_debito", "conta_credito", "valor", "historico", "documento", "origem"})
		n := 0
		var total decimal.Decimal
		for _, l := range lancs {
			_ = w.Write([]string{br.DataBRDe(l.Data), planilha.SeguroTexto(l.Deb.texto()), planilha.SeguroTexto(l.Cred.texto()), br.VirgulaDe(l.Valor, 2), planilha.SeguroTexto(l.Hist), planilha.SeguroTexto(l.Doc), l.Origem})
			n++
			total = total.Add(l.Valor)
		}
		w.Flush()
		id := uuid.Must(uuid.NewV7())
		nome := fmt.Sprintf("exportacao_contabil_%s.csv", mes.Format("200601"))
		chave := fmt.Sprintf("contabilidade/%s/%s", id, nome)
		if err := s.st.Put(ctx, chave, buf.Bytes()); err != nil {
			return err
		}
		resumo := map[string]any{"lancamentos": n, "valor_total": total.StringFixed(2), "formato": "CSV genérico: data; conta débito; conta crédito; valor; histórico; documento; origem", "contas_sem_depara": len(semMapa)}
		g = ContabGeracao{ID: id, Tipo: "exportacao_generica", Competencia: mes.Format("2006-01"), NomeArquivo: nome, Gerado: true, SHA256: token.HashHexDe(buf.Bytes()), Bytes: int64(buf.Len()), Pendencias: []sped.PendenciaSPED{}, Resumo: resumo, AtorNome: p.Nome, CriadoEm: time.Now()}
		if err := inserirGeracao(ctx, tx, g, mes, chave, p.Tipo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "contab_geracao", id, "exportacao_gerada", map[string]any{"competencia": g.Competencia, "lancamentos": n})
	})
	return g, err
}

// inserirGeracao registra um arquivo (ou a tentativa barrada por pendências, sem chave) no histórico de gerações: o único INSERT
// de contab_geracoes, usado pela exportação genérica, pelos layouts do CON-07 e pelos SPED.
func inserirGeracao(ctx context.Context, tx pgx.Tx, g ContabGeracao, mes time.Time, chave, atorTipo string) error {
	pj, err := json.Marshal(g.Pendencias)
	if err != nil {
		return err
	}
	rj, err := json.Marshal(g.Resumo)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO contab_geracoes (id, tenant_id, tipo, competencia, loja_id, versao_leiaute, nome_arquivo, arquivo, sha256, bytes, pendencias, resumo, ator_tipo, ator_nome)
		VALUES ($1, app_tenant(), $2, $3::date, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		g.ID, g.Tipo, mes.Format("2006-01-02"), g.LojaID, g.VersaoLeiaute, g.NomeArquivo, chave, g.SHA256, g.Bytes, pj, rj, atorTipo, g.AtorNome)
	return err
}

// ---------- Pacote de XML (YT-05) pelo portal ----------

// ListarPacotes é o histórico do pacote de XML da empresa aberta (o mesmo service do menu Fiscal).
func (s *Service) ListarPacotes(ctx context.Context) ([]pacote.Pacote, error) {
	if _, err := contadorEmpresa(ctx, EscNotas+"|"+EscArquivos); err != nil {
		return nil, err
	}
	return s.pacote.Listar(ctx)
}

// ContarPacote conta o que entra no pacote do mês (a mesma conta da empresa, sem efeito algum); a rota e a ferramenta MCP chamam esta.
func (s *Service) ContarPacote(ctx context.Context, mes string) (pacote.Contagem, error) {
	if _, err := contadorEmpresa(ctx, EscNotas+"|"+EscArquivos); err != nil {
		return pacote.Contagem{}, err
	}
	return s.pacote.Contar(ctx, mes, nil, nil)
}

// VerPacote devolve um pacote do histórico (progresso e resultado); o ZIP sai só pelo portal (BaixarPacote).
func (s *Service) VerPacote(ctx context.Context, id uuid.UUID) (pacote.Pacote, error) {
	if _, err := contadorEmpresa(ctx, EscNotas+"|"+EscArquivos); err != nil {
		return pacote.Pacote{}, err
	}
	return s.pacote.Obter(ctx, id)
}

// GerarPacote pede o pacote do mês (segundo plano); a geração fica na auditoria da empresa com o contador como ator.
func (s *Service) GerarPacote(ctx context.Context, mes string) (pacote.Pacote, error) {
	if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
		return pacote.Pacote{}, err
	}
	return s.pacote.Gerar(ctx, pacote.EntradaPacote{Mes: mes})
}
