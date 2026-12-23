package contabilidade

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// DUP-195: o roteiro de gerar um arquivo SPED, escrito uma vez. A EFD ICMS/IPI (sped) e a EFD Contribuições (contrib) só
// montam a especificação com o que é de cada uma; permissão do contador, transação, validação, pendências, resumo, nome e
// chave do arquivo, registro em contab_geracoes e auditoria são os mesmos aqui.

// arquivoSPED é o que cada EFD devolve depois de gerar o arquivo.
type arquivoSPED struct {
	Conteudo []byte
	SHA256   string
	Linhas   int
	Contagem map[string]int
	Resumo   map[string]any       // os campos do resumo que só esta EFD tem
	Extra    []sped.PendenciaSPED // pendências que só se sabem depois de gerar (o E116 da EFD ICMS/IPI)
}

// parteSPED é o que a coleta de cada EFD entrega ao roteiro.
type parteSPED struct {
	pendencias []sped.PendenciaSPED // a validação e os avisos da coleta, nesta ordem
	documentos int
	cnpj       string // do estabelecimento, para o nome do arquivo
	gerar      func() arquivoSPED
}

// especificacaoSPED são os ganchos de cada arquivo. Só `coletar` e `versao` fazem trabalho; o resto é dado.
type especificacaoSPED struct {
	tipo        string // contab_geracoes.tipo
	nomeArquivo string // SPED_<nomeArquivo>_<cnpj>_<AAAAMM>.txt
	auditoria   string // a ação gravada na auditoria
	competencia string
	msgNotas    string // quando a empresa não liberou a leitura das notas
	lojaID      *uuid.UUID
	// conferir é uma regra a mais de quem só confere o mês (gravar = false); nil = nenhuma.
	conferir func(p authctx.Principal) error
	// preparar é uma recusa a mais, depois das permissões e antes de coletar (a EFD ICMS/IPI dispensada do Simples); nil = nenhuma.
	preparar func(ctx context.Context) error
	versao   func(mes time.Time) (cod, guia string)
	coletar  func(ctx context.Context, tx pgx.Tx, mes time.Time, ct contadorDados) (parteSPED, error)
	// auditar acrescenta ao que a auditoria registra além do comum (a loja, na EFD ICMS/IPI).
	auditar map[string]any
	// aposGravar roda depois do registro e antes da auditoria, na mesma transação (as regras do F100); nil = nada.
	aposGravar func(ctx context.Context, tx pgx.Tx) error
}

// geracaoSPED é o resultado da montagem, antes de ir ao armazenamento e ao banco.
type geracaoSPED struct {
	g     ContabGeracao
	arq   arquivoSPED
	chave string
}

// montar junta a coleta, as pendências e o arquivo na geração. Não toca em banco nem em armazenamento: é onde ficam as regras.
// nPend é a contagem das pendências do contador que bloqueiam o mês.
func (e especificacaoSPED) montar(mes time.Time, ator string, parte parteSPED, nPend int, id uuid.UUID) geracaoSPED {
	pend := parte.pendencias
	comPend := false
	if nPend > 0 {
		pend = append(pend, pendBloqueante(nPend))
		comPend = true
	}
	arq := parte.gerar()
	pend = append(pend, arq.Extra...)
	bloq := sped.Bloqueantes(pend)
	cod, guia := e.versao(mes)
	resumo := map[string]any{
		"bloqueantes": bloq, "bloq_pendencia": comPend, "avisos": len(pend) - bloq, "guia": guia, "registros": arq.Contagem, "linhas": arq.Linhas,
		"documentos": parte.documentos,
	}
	maps.Copy(resumo, arq.Resumo)
	if pend == nil {
		pend = []sped.PendenciaSPED{}
	}
	nome, chave := "", ""
	if bloq == 0 {
		nome = fmt.Sprintf("SPED_%s_%s_%s.txt", e.nomeArquivo, parte.cnpj, mes.Format("200601"))
		chave = fmt.Sprintf("contabilidade/%s/%s", id, nome)
	}
	g := ContabGeracao{ID: id, Tipo: e.tipo, Competencia: mes.Format("2006-01"), LojaID: e.lojaID, VersaoLeiaute: cod, NomeArquivo: nome, Pendencias: pend, Resumo: resumo, AtorNome: ator}
	for _, x := range pend {
		if x.Gravidade == sped.Bloqueante {
			g.Bloqueantes++
		} else {
			g.Avisos++
		}
	}
	return geracaoSPED{g: g, arq: arq, chave: chave}
}

// selar marca como gerado o que não tem pendência bloqueante, com o hash e o tamanho do arquivo.
func (m *geracaoSPED) selar() {
	m.g.Gerado = m.g.Bloqueantes == 0
	if m.g.Gerado {
		m.g.SHA256, m.g.Bytes = m.arq.SHA256, int64(len(m.arq.Conteudo))
	}
}

// auditoriaDe é o que a auditoria guarda da geração.
func (e especificacaoSPED) auditoriaDe(g ContabGeracao) map[string]any {
	a := map[string]any{"competencia": g.Competencia, "gerado": g.Gerado, "bloqueantes": g.Bloqueantes, "sha256": g.SHA256}
	maps.Copy(a, e.auditar)
	return a
}

// gerarArquivoSPED é o roteiro dos dois arquivos. `gravar = false` só confere: roda a coleta, a validação e a apuração e devolve o
// que achou, sem guardar arquivo nem registro. Com `gravar`, pendências bloqueantes impedem o arquivo (fica o registro com elas);
// sem elas, o arquivo vai ao armazenamento com o hash e a versão do leiaute. O Nitrous nunca transmite.
func gerarArquivoSPED(ctx context.Context, s *Service, esp especificacaoSPED, gravar bool) (ContabGeracao, error) {
	esc := EscArquivos
	if !gravar {
		esc = EscArquivos + "|" + EscNotas // a checagem só lê: quem vê as notas confere o mês
	}
	p, err := contadorEmpresa(ctx, esc)
	if err != nil {
		return ContabGeracao{}, err
	}
	if !gravar && esp.conferir != nil {
		if err := esp.conferir(p); err != nil {
			return ContabGeracao{}, err
		}
	}
	if err := perms.Require(ctx, EscNotas); err != nil {
		return ContabGeracao{}, apperr.Forbidden(esp.msgNotas)
	}
	mes, err := s.mesDe(esp.competencia)
	if err != nil {
		return ContabGeracao{}, err
	}
	if esp.preparar != nil {
		if err := esp.preparar(ctx); err != nil {
			return ContabGeracao{}, err
		}
	}
	ct, err := s.dadosDoContador(ctx, p.ContadorID)
	if err != nil {
		return ContabGeracao{}, err
	}
	var g ContabGeracao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		parte, err := esp.coletar(ctx, tx, mes, ct)
		if err != nil {
			return err
		}
		nPend, err := pendenciasQueBloqueiam(ctx, tx, mes)
		if err != nil {
			return err
		}
		m := esp.montar(mes, p.Nome, parte, nPend, uuid.Must(uuid.NewV7()))
		m.g.CriadoEm = time.Now()
		g = m.g
		if !gravar {
			return nil
		}
		m.selar()
		g = m.g
		if g.Gerado {
			if err := s.st.Put(ctx, m.chave, m.arq.Conteudo); err != nil {
				return err
			}
		}
		if err := inserirGeracao(ctx, tx, g, mes, m.chave, p.Tipo); err != nil {
			return err
		}
		if esp.aposGravar != nil {
			if err := esp.aposGravar(ctx, tx); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "contab_geracao", g.ID, esp.auditoria, esp.auditoriaDe(g)); err != nil {
			return err
		}
		return atualizarResumo(ctx, tx, mes)
	})
	return g, err
}
