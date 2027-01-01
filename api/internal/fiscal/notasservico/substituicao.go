package notasservico

// Substituição de NFS-e no padrão nacional. A nota nova leva o grupo «subst» na DPS (chave da substituída, cMotivo e xMotivo) e a
// Sefin cancela a anterior por substituição ao autorizar a nova. Fonte dos códigos e dos limites: XSD oficial embutido em
// fiscal/nfse/schemas (TSCodJustSubst, TSMotivo e TCSubstituicao).
//
// Fica desligada por padrão e é ligada loja a loja pelo administrador. O fluxo é: criar a substituta como rascunho (cópia da nota
// aprovada), corrigir e emitir pelo caminho de sempre, que já trata resposta perdida e DPS duplicada.

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const msgSubstituicaoDesligada = "A substituição de NFS-e está desativada nesta loja. O administrador pode ativá-la em Configurações da NFS-e."

var motivosSubstituicao = map[string]string{
	"01": "Desenquadramento de NFS-e do Simples Nacional",
	"02": "Enquadramento de NFS-e no Simples Nacional",
	"03": "Inclusão retroativa de imunidade ou isenção",
	"04": "Exclusão retroativa de imunidade ou isenção",
	"05": "Rejeição de NFS-e pelo tomador ou pelo intermediário",
	"99": "Outros",
}

type SubstituicaoInput struct {
	Motivo        string `json:"motivo" enum:"01,02,03,04,05,99" doc:"01 desenquadramento do Simples, 02 enquadramento no Simples, 03 inclusão retroativa de imunidade/isenção, 04 exclusão retroativa de imunidade/isenção, 05 rejeição pelo tomador ou intermediário, 99 outros"`
	Justificativa string `json:"justificativa,omitempty" required:"false" maxLength:"255" doc:"De 15 a 255 caracteres; obrigatória no motivo 99"`
}

// NotaServicoLigada é a outra ponta de uma substituição.
type NotaServicoLigada struct {
	ID         uuid.UUID `json:"id"`
	Numero     int64     `json:"numero" doc:"Número da DPS"`
	NumeroNFSe string    `json:"numero_nfse"`
	Status     string    `json:"status" enum:"aberta,enviando,aprovada,reprovada,cancelada,denegada"`
}

func (n NotaServicoLigada) rotulo() string {
	return rotuloNota(n.Numero, n.NumeroNFSe)
}

func rotuloNota(numero int64, nfse string) string {
	if nfse != "" {
		return "NFS-e nº " + nfse
	}
	return "nota com DPS nº " + strconv.FormatInt(numero, 10)
}

// liberacaoLoja é uma opção da NFS-e que nasce desligada e que só o administrador liga, loja a loja. tambem são outras colunas que
// acompanham a chave ($2), no mesmo UPDATE.
type liberacaoLoja struct{ coluna, evento, oQue, tambem string }

// DefinirSubstituicao liga ou desliga a substituição na loja.
func (s *Service) DefinirSubstituicao(ctx context.Context, lojaID uuid.UUID, ligada bool) (ConfigNFSe, error) {
	return s.definirLiberacao(ctx, lojaID, ligada, liberacaoLoja{"substituicao", "substituicao", "a substituição de NFS-e", ""})
}

// DefinirObra liga ou desliga os dados de obra (construção civil) na loja.
func (s *Service) DefinirObra(ctx context.Context, lojaID uuid.UUID, ligada bool) (ConfigNFSe, error) {
	return s.definirLiberacao(ctx, lojaID, ligada, liberacaoLoja{"obra", "obra", "os dados de obra na NFS-e", ""})
}

// DefinirIBSCBSProducao liga ou desliga o envio do IBS/CBS em produção (rtc-55). Ligar também põe a loja em «emitir»; desligar o que
// estava ligado volta para «informativo» (quem nunca ligou fica como está).
func (s *Service) DefinirIBSCBSProducao(ctx context.Context, lojaID uuid.UUID, ligada bool) (ConfigNFSe, error) {
	return s.definirLiberacao(ctx, lojaID, ligada, liberacaoLoja{"ibscbs_producao", "ibscbs_producao", "o envio do IBS/CBS da NFS-e em produção",
		", ibscbs_modo = CASE WHEN $2 THEN 'emitir' WHEN ibscbs_producao THEN 'informativo' ELSE ibscbs_modo END"})
}

// DefinirIBSCBSHomologacao liga ou desliga o IBS/CBS só nas notas de homologação: não toca no modo da loja nem na produção.
func (s *Service) DefinirIBSCBSHomologacao(ctx context.Context, lojaID uuid.UUID, ligada bool) (ConfigNFSe, error) {
	return s.definirLiberacao(ctx, lojaID, ligada, liberacaoLoja{"ibscbs_homologacao", "ibscbs_homologacao", "o IBS/CBS da NFS-e em homologação", ""})
}

// DefinirLeiaute102 liga ou desliga o leiaute 1.02 da NFS-e na loja, um ambiente por vez (nfse102-56). Desligado, vai o 1.01. A nota
// já enviada continua no leiaute em que saiu (consulta e cancelamento).
func (s *Service) DefinirLeiaute102(ctx context.Context, lojaID uuid.UUID, producao, ligada bool) (ConfigNFSe, error) {
	if producao && ligada {
		if motivo := motivoProducao102Indisponivel(); motivo != "" {
			if _, err := perms.ExigirAdministradorNoNavegador(ctx, "Somente o administrador, pelo navegador, pode ativar ou desativar o leiaute 1.02 da NFS-e em produção."); err != nil {
				return ConfigNFSe{}, err
			}
			return ConfigNFSe{}, apperr.InvalidMsg(motivo)
		}
	}
	l := liberacaoLoja{"leiaute102_homologacao", "leiaute102_homologacao", "o leiaute 1.02 da NFS-e em homologação", ""}
	if producao {
		l = liberacaoLoja{"leiaute102_producao", "leiaute102_producao", "o leiaute 1.02 da NFS-e em produção", ""}
	}
	return s.definirLiberacao(ctx, lojaID, ligada, l)
}

func (s *Service) definirLiberacao(ctx context.Context, lojaID uuid.UUID, ligada bool, l liberacaoLoja) (ConfigNFSe, error) {
	if _, err := perms.ExigirAdministradorNoNavegador(ctx, "Somente o administrador, pelo navegador, pode ativar ou desativar "+l.oQue+"."); err != nil {
		return ConfigNFSe{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out ConfigNFSe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := garantirLoja(ctx, tx, loja); err != nil {
			return err
		}
		// x:ok sql: a coluna e o complemento vêm das liberações fixas acima
		if _, err := tx.Exec(ctx, `UPDATE nfse_lojas SET `+l.coluna+` = $2`+l.tambem+`, updated_at = now() WHERE loja_id = $1`, loja, ligada); err != nil {
			return err
		}
		evento := l.evento + "_desligada"
		if ligada {
			evento = l.evento + "_ligada"
		}
		if err := audit.Log(ctx, tx, "nfse_loja", loja, evento, map[string]any{"loja": loja}); err != nil {
			return err
		}
		var err error
		if out, err = s.lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver")); err != nil {
			return err
		}
		return preencherPrazos(ctx, tx, &out)
	})
	return out, err
}

// Substituir cria o rascunho da nota substituta de uma NFS-e aprovada. Nada vai à Sefin aqui: a substituta é emitida por Emitir.
// Ela nasce sem a venda e sem a conta a receber (uma ativa por vez): passam para ela quando a Sefin autoriza.
func (s *Service) Substituir(ctx context.Context, id uuid.UUID, in SubstituicaoInput) (NotaServico, error) {
	for _, p := range []string{"fiscal.nfse.emitir", "fiscal.nfse.criar"} {
		if err := perms.Require(ctx, p); err != nil {
			return NotaServico{}, err
		}
	}
	f := apperr.Fields{}
	if _, ok := motivosSubstituicao[in.Motivo]; !ok {
		f.Add("motivo", "Escolha o motivo da substituição.")
	}
	// xMotivo é TSString no XSD: uma linha só, em Latin-1.
	in.Justificativa = texto.Espacos(texto.PontuacaoSimples(in.Justificativa))
	if strings.ContainsFunc(in.Justificativa, texto.ForaDoLeiaute) {
		f.Add("justificativa", "Use apenas letras, números e pontuação comuns, sem emojis nem símbolos especiais.")
	}
	if n := utf8.RuneCountInString(in.Justificativa); (n > 0 || in.Motivo == "99") && (n < 15 || n > 255) {
		f.Add("justificativa", "A justificativa tem de 15 a 255 caracteres.")
	}
	if err := f.Err(); err != nil {
		return NotaServico{}, err
	}
	var out NotaServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		original, err := s.lerNota(ctx, tx, id, true)
		if err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx, original.LojaID, false)
		if err != nil {
			return err
		}
		if !cfg.Substituicao {
			return apperr.Conflict(msgSubstituicaoDesligada)
		}
		if original.Origem == "importada" {
			return apperr.Conflict("Esta NFS-e foi importada do XML de outro sistema: substitua-a no sistema que a emitiu.")
		}
		if original.Status != Aprovada || original.Chave == "" {
			return apperr.Conflict("Só é possível substituir uma NFS-e aprovada.")
		}
		if original.SubstituidaPor != nil && original.SubstituidaPor.Status != Cancelada {
			return apperr.Conflict("Esta nota já tem a substituta (" + original.SubstituidaPor.rotulo() + "). Abra-a para corrigir e emitir, ou exclua o rascunho.")
		}
		if cfg.Ambiente != original.Ambiente {
			return apperr.Conflict("A nota original e a loja estão em ambientes diferentes (produção e homologação). Ajuste o ambiente nas Configurações da NFS-e.")
		}
		entrada := original.paraEntrada()
		entrada.Competencia = original.Competencia // o serviço e a competência são os mesmos
		nova, err := s.criarTx(ctx, tx, entrada, "manual", nil, nil)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE notas_servico SET substitui_id = $2, substituicao_motivo = $3, substituicao_justificativa = $4 WHERE id = $1`, nova.ID, original.ID, in.Motivo, in.Justificativa); err != nil {
			return db.UnicaEmConflito(err, "Esta nota já tem uma substituta.")
		}
		if err := audit.Log(ctx, tx, "nota_servico", original.ID, "substituicao_iniciada", map[string]any{"substituta": nova.ID, "motivo": in.Motivo}); err != nil {
			return err
		}
		out, err = s.lerNota(ctx, tx, nova.ID, false)
		return err
	})
	return out, err
}

// CancelaAoEmitir diz qual NFS-e a emissão desta nota cancela ("" quando não é uma substituta): é o que quem aprova o pedido de um
// agente precisa ler antes de decidir.
func (s *Service) CancelaAoEmitir(ctx context.Context, id uuid.UUID) (string, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.nfse.emitir"); err != nil {
		return "", err
	}
	var rotulo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var numero int64
		var nfse string
		ok, err := db.Opcional(tx.QueryRow(ctx, `SELECT n.loja_id, o.numero, coalesce(o.numero_nfse,'') FROM notas_servico n JOIN notas_servico o ON o.id = n.substitui_id
			WHERE n.id = $1 AND n.deleted_at IS NULL`, id), &loja, &numero, &nfse)
		if !ok {
			return err
		}
		// quem não alcança a loja não abre pedido nem fica sabendo o número da nota
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		rotulo = rotuloNota(numero, nfse)
		return nil
	})
	return rotulo, err
}

// substituicaoDaEmissao confere a original na hora de transmitir a substituta e devolve o grupo «subst». Nota que não substitui
// outra devolve nil: a DPS sai como sempre.
func (s *Service) substituicaoDaEmissao(ctx context.Context, tx pgx.Tx, n NotaServico) (*fiscal.SubstituicaoNFSe, error) {
	if n.Substitui == nil {
		return nil, nil
	}
	if authctx.Atual(ctx).Canal == "mcp" {
		return nil, apperr.Forbidden("Emitir a nota substituta cancela a anterior: emita pela tela ou solicite a aprovação.")
	}
	original, err := s.lerNota(ctx, tx, n.Substitui.ID, true)
	if err != nil {
		return nil, err
	}
	var ligada bool
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT substituicao FROM nfse_lojas WHERE loja_id = $1), false)`, original.LojaID).Scan(&ligada); err != nil {
		return nil, err
	}
	if !ligada {
		return nil, apperr.Conflict(msgSubstituicaoDesligada)
	}
	if original.Status != Aprovada || original.Chave == "" {
		return nil, apperr.Conflict("A nota a substituir não está mais aprovada: exclua este rascunho e crie uma nova nota.")
	}
	if original.Ambiente != n.Ambiente {
		return nil, apperr.Conflict("A nota substituta e a original precisam ser do mesmo ambiente.")
	}
	return &fiscal.SubstituicaoNFSe{Chave: original.Chave, Motivo: n.SubstituicaoMotivo, Justificativa: n.SubstituicaoJustificativa}, nil
}

// concluirSubstituicao marca a original como cancelada por substituição e passa a venda e a conta a receber para a substituta,
// na mesma transação da autorização. A original guarda o vínculo (os índices de nota ativa ignoram as canceladas).
func (s *Service) concluirSubstituicao(ctx context.Context, tx pgx.Tx, n NotaServico, numeroNFSe string) error {
	if n.Substitui == nil {
		return nil
	}
	motivo := "Substituída pela " + rotuloNota(n.Numero, numeroNFSe) + ": " + motivosSubstituicao[n.SubstituicaoMotivo]
	if n.SubstituicaoJustificativa != "" {
		motivo += ". " + n.SubstituicaoJustificativa
	}
	if _, err := tx.Exec(ctx, `UPDATE notas_servico SET status = 'cancelada', cancelada_em = coalesce(cancelada_em, now()), motivo_cancelamento = $2, updated_at = now() WHERE id = $1`, n.Substitui.ID, motivo); err != nil {
		return err
	}
	// Só o vínculo que nenhuma outra nota ativa pegou nesse meio tempo (a original pode ter sido cancelada antes, por consulta).
	for _, col := range []string{"pedido_id", "lancamento_id"} {
		// x:ok sql: a coluna vem da lista fixa acima
		if _, err := tx.Exec(ctx, `UPDATE notas_servico n SET `+col+` = o.`+col+` FROM notas_servico o
			WHERE n.id = $1 AND o.id = $2 AND o.`+col+` IS NOT NULL AND NOT EXISTS (SELECT 1 FROM notas_servico a
				WHERE a.`+col+` = o.`+col+` AND a.id NOT IN ($1, $2) AND a.deleted_at IS NULL AND a.status NOT IN ('cancelada','reprovada','denegada'))`, n.ID, n.Substitui.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE notas_servico n SET origem = o.origem FROM notas_servico o WHERE n.id = $1 AND o.id = $2 AND n.pedido_id IS NOT NULL`, n.ID, n.Substitui.ID); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "nota_servico", n.Substitui.ID, "substituida", map[string]any{"substituta": n.ID, "numero_nfse": numeroNFSe})
}

// ligacoes preenche as duas pontas da substituição e diz se a nota pode ser substituída.
func ligacoes(ctx context.Context, tx pgx.Tx, n *NotaServico, substituiID *uuid.UUID, lojaLigada bool) error {
	ler := func(filtro string, id uuid.UUID) (*NotaServicoLigada, error) {
		var l NotaServicoLigada
		ok, err := db.Opcional(tx.QueryRow(ctx, `SELECT id, numero, coalesce(numero_nfse,''), status FROM notas_servico WHERE `+filtro+` LIMIT 1`, id), &l.ID, &l.Numero, &l.NumeroNFSe, &l.Status)
		if !ok {
			return nil, err
		}
		return &l, err
	}
	var err error
	if substituiID != nil {
		if n.Substitui, err = ler("id = $1", *substituiID); err != nil {
			return err
		}
	}
	// A substituta que vale: a não cancelada vem antes de uma já cancelada.
	if n.SubstituidaPor, err = ler("substitui_id = $1 AND deleted_at IS NULL AND status <> 'denegada' ORDER BY status = 'cancelada', created_at DESC", n.ID); err != nil {
		return err
	}
	n.PodeSubstituir = lojaLigada && n.Status == Aprovada && n.Chave != "" && n.Origem != "importada" &&
		(n.SubstituidaPor == nil || n.SubstituidaPor.Status == Cancelada)
	return nil
}
