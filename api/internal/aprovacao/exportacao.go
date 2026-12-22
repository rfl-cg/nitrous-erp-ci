package aprovacao

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// ConfigSaida é a política de exportação da empresa (acesso_config); nulo = sem limite naquela faixa.
type ConfigSaida struct {
	MotivoAcima  *int `json:"motivo_acima" doc:"Exportar mais linhas que isto pede o motivo; vazio = nunca"`
	AprovarAcima *int `json:"aprovar_acima" doc:"Exportar mais linhas que isto pede a aprovação de outra pessoa; vazio = nunca"`
	Marca        bool `json:"marca" doc:"Grava nome, data e hora no arquivo exportado (aba «Origem» e rodapé do PDF)"`
}

// LerConfigSaida lê a política na transação (sob RLS).
func LerConfigSaida(ctx context.Context, tx pgx.Tx) (ConfigSaida, error) {
	var c ConfigSaida
	err := tx.QueryRow(ctx, `SELECT exportar_motivo_acima,exportar_aprovar_acima,exportar_marca FROM acesso_config`).Scan(&c.MotivoAcima, &c.AprovarAcima, &c.Marca)
	if err == pgx.ErrNoRows {
		return ConfigSaida{}, nil
	}
	return c, err
}

// PedidoSaida é o que a tela diz ao exportar: o motivo (header X-Motivo-Exportacao) e se só quer pedir a autorização.
type PedidoSaida struct {
	Motivo string
	Pedir  bool
}

// Saida é uma exportação (lista, relatório, agendado) a conferir. Modulo é a chave do modo do motor («relatorios», «cadastros», «itens»):
// fora de «ativo» nada muda. Linhas e Cabecalho entram no hash: a autorização vale só para este conteúdo.
type Saida struct {
	Modulo    string
	Titulo    string
	Cabecalho []string
	Linhas    [][]string
	Motivo    string
	Pedir     bool // só pedir a autorização (POST de «solicitar»), sem gerar o arquivo
	Agendada  bool // rodada sem pessoa na tela: se exigir aprovação, a rodada falha em vez de pedir
	// Total é o número de linhas do relatório inteiro quando Linhas traz só a página que vai ao papel (PRINT-03): os limites de motivo e
	// de aprovação contam o maior dos dois. 0 = Linhas é o conteúdo inteiro.
	Total     int
	Impressao bool // PRINT-02: impressão pela tela, não arquivo (só muda a trilha; a autorização vale para o mesmo conteúdo)
}

// ProtegerSaida é o guarda único de toda exportação: motivo acima de N linhas, aprovação de outra pessoa acima de M (consumida uma vez,
// presa ao conteúdo, à pessoa e à loja) e a origem (marca) do arquivo. Devolve a origem a gravar no arquivo ("" sem marca).
func (s *Service) ProtegerSaida(ctx context.Context, in Saida) (string, error) {
	u := authctx.Atual(ctx)
	if acesso.ModoEm(u.AcessoModos, in.Modulo) != acesso.ModoAtivo {
		if in.Pedir {
			return "", apperr.Conflict("A exportação não exige aprovação.")
		}
		return "", nil
	}
	n := len(in.Linhas)
	// O navegador só aceita bytes no cabeçalho. O POST de solicitação já usa JSON UTF-8.
	motivo := in.Motivo
	if !in.Pedir && strings.HasPrefix(motivo, "utf8:") {
		var err error
		motivo, err = url.PathUnescape(strings.TrimPrefix(motivo, "utf8:"))
		if err != nil || !utf8.ValidString(motivo) {
			return "", apperr.InvalidMsg("O motivo da exportação é inválido.")
		}
	}
	if utf8.RuneCountInString(motivo) > 300 {
		return "", apperr.InvalidMsg("Use até 300 caracteres no motivo da exportação.")
	}
	motivo = strings.TrimSpace(motivo)
	origem := ""
	err := s.txComLinks(ctx, func(s *Service, tx pgx.Tx) error {
		cfg, err := LerConfigSaida(ctx, tx)
		if err != nil {
			return err
		}
		conta := max(n, in.Total)
		exige := cfg.AprovarAcima != nil && conta > *cfg.AprovarAcima
		if (exige || cfg.MotivoAcima != nil && conta > *cfg.MotivoAcima) && motivo == "" {
			ato := "exportação"
			if in.Impressao {
				ato = "impressão"
			}
			return apperr.InvalidCode("motivo_exportacao", map[string]string{"motivo": "Informe o motivo da " + ato + "."})
		}
		switch {
		case exige && in.Agendada:
			return apperr.ConflictCode(CodigoNecessaria, "A exportação passa do limite sem aprovação e não pode rodar sozinha.")
		case exige:
			b, err := json.Marshal([]any{in.Titulo, in.Cabecalho, in.Linhas, motivo})
			if err != nil {
				return err
			}
			if err = s.Exportacao(ctx, tx, token.Hash(string(b)), n, in.Titulo, motivo, in.Pedir); err != nil {
				return err
			}
			if in.Pedir {
				return nil
			}
		case in.Pedir:
			return apperr.Conflict("A exportação não exige aprovação.")
		}
		id := uuid.Must(uuid.NewV7())
		if cfg.Marca {
			var empresa string
			if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
				return err
			}
			// nomes cortados: a identificação, no fim, precisa caber na linha do rodapé
			origem = texto.Reticencias(u.Nome, 50) + " · " + texto.Reticencias(empresa, 50) + " · " + br.DataHoraBREm(time.Now()) + " · " + id.String()
		}
		detalhe := map[string]any{"linhas": n, "motivo": motivo, "relatorio": in.Titulo, "modulo": in.Modulo}
		if in.Impressao {
			detalhe["impressao"] = true
		}
		return audit.Log(ctx, tx, "exportacao", id, "exportada", detalhe)
	})
	if err != nil {
		return "", err
	}
	return origem, nil
}

// PoliticaDaTela é a política de saída que vale para a pessoa neste módulo: vazia enquanto o motor não está em «ativo».
func PoliticaDaTela(ctx context.Context, tx pgx.Tx, modulo string) (ConfigSaida, error) {
	if acesso.ModoEm(authctx.Atual(ctx).AcessoModos, modulo) != acesso.ModoAtivo {
		return ConfigSaida{}, nil
	}
	return LerConfigSaida(ctx, tx)
}

// Controla diz se a saída (arquivo ou impressão) passa por alguma regra: motivo, aprovação ou identificação.
func (c ConfigSaida) Controla() bool {
	return c.Marca || c.MotivoAcima != nil || c.AprovarAcima != nil
}

// Exportacao prende a autorização a quem pede, à loja e ao conteúdo efetivamente visível.
func (s *Service) Exportacao(ctx context.Context, tx pgx.Tx, hash []byte, linhas int, titulo, motivo string, pedir bool) error {
	p := authctx.Atual(ctx)
	if p.Beneficiado() == uuid.Nil || p.LojaID == uuid.Nil {
		return apperr.Forbidden("Escolha uma loja para solicitar a exportação.")
	}
	if err := perms.RequireLoja(ctx, tx, p.LojaID); err != nil {
		return err
	}
	if !pedir {
		tag, err := tx.Exec(ctx, `UPDATE aprovacoes SET estado='consumida',consumida_em=now() WHERE id=(SELECT id FROM aprovacoes WHERE tipo='exportacao' AND solicitante_usuario_id=$1 AND loja_id=$2 AND valor=$3 AND hash_alvo=$4 AND estado='aprovada' AND expira_em>now() ORDER BY decidida_em LIMIT 1 FOR UPDATE) AND estado='aprovada'`, p.Beneficiado(), p.LojaID, linhas, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.ConflictCode(CodigoNecessaria, "Solicite aprovação para exportar este relatório.")
		}
		return nil
	}
	if err := s.atualizar(ctx, tx, nil, nil); err != nil { // fecha o que venceu: o índice único só deixa um pedido aberto por conteúdo
		return err
	}
	// o mesmo pedido (pessoa, loja e conteúdo) não abre outro enquanto há um pendente ou aprovado e ainda não usado
	var ja bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM aprovacoes WHERE tipo='exportacao' AND solicitante_usuario_id=$1 AND loja_id=$2 AND hash_alvo=$3 AND estado IN ('pendente','aprovada') AND expira_em>now())`, p.Beneficiado(), p.LojaID, hash).Scan(&ja); err != nil {
		return err
	}
	if ja {
		return nil
	}
	id := uuid.Must(uuid.NewV7())
	tag, err := tx.Exec(ctx, `INSERT INTO aprovacoes(id,tenant_id,tipo,alvo_id,loja_id,alvo_descricao,valor,hash_alvo,solicitante_usuario_id,solicitante_nome,solicitante_id,beneficiario_id,motivo_pedido,expira_em,fluxo)
 VALUES($1,app_tenant(),'exportacao',$1,$2,$3,$4,$5,$6,$7,$8,$6,$9,now()+interval '4 hours','{}') ON CONFLICT DO NOTHING`, id, p.LojaID, titulo, linhas, hash, p.Beneficiado(), p.Nome, p.AtorID(), motivo)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	a, err := obter(ctx, tx, id, false)
	if err != nil {
		return err
	}
	return s.registrar(ctx, tx, a, eventos.AprovacaoSolicitada, "solicitada", map[string]any{"linhas": linhas})
}
