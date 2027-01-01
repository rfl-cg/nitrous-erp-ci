package concorrentes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

func usd(micro int64) string {
	c := (micro + 5_000) / 10_000
	return fmt.Sprintf("US$ %d,%02d", c/100, c%100)
}

func tetoAtingido(g MonitorGasto) error {
	e := apperr.Conflict("O teto de gasto de IA de hoje (" + usd(g.TetoMicroUSD) + ") foi atingido. A leitura automática será retomada amanhã; até lá, lance os preços manualmente.").(*apperr.Error)
	e.Code = "teto-ia"
	return e
}

// Ler manda as páginas (ou o texto) do envio para a IA e guarda as linhas lidas para a conferência. Recusa quando o teto diário de
// gasto de IA da empresa já foi atingido. Nada vira preço aqui.
func (s *Service) Ler(ctx context.Context, id uuid.UUID) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEnvio{}, err
	}
	// a leitura do encarte chama o provedor fora do razão de gasto: o perfil de IA (módulo de canais, §23.8, e o canal do app) vale aqui
	if err := acesso.ExigirModuloIA(ctx, acesso.IACanais); err != nil {
		return MonitorEnvio{}, err
	}
	if err := acesso.ExigirCanalIA(ctx, "app"); err != nil {
		return MonitorEnvio{}, err
	}
	if s.leitor == nil {
		e := apperr.Conflict("A leitura por IA não está configurada. Lance os preços manualmente.").(*apperr.Error)
		e.Code = "ia-indisponivel"
		return MonitorEnvio{}, e
	}
	var env MonitorEnvio
	var previsto Previsto
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if env, err = lerEnvio(ctx, tx, id, true); err != nil {
			return err
		}
		if env.Status != "rascunho" || env.Tipo == "manual" {
			return apperr.Conflict("Este envio não pode ser lido pela IA.")
		}
		if env.Tipo == "texto" && strings.TrimSpace(env.Texto) == "" {
			return apperr.InvalidMsg("Cole o texto do encarte.")
		}
		if env.Tipo != "texto" && env.Paginas == 0 {
			return apperr.InvalidMsg("Envie ao menos uma página do encarte.")
		}
		var lendo bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(lendo_desde > now() - interval '3 minutes', false) FROM monitor_envios WHERE id = $1`, id).Scan(&lendo); err != nil {
			return err
		}
		if lendo {
			return apperr.Conflict("Este encarte já está sendo lido. Aguarde alguns segundos.")
		}
		// o destino e o pior caso do custo saem antes de gastar; sem provedor que sirva, nem reserva
		if previsto, err = s.previsao(ctx, tx, env); err != nil {
			return err
		}
		// trava a linha de configuração da empresa: as leituras simultâneas passam por aqui uma de cada vez e enxergam a reserva das outras
		if _, err := tx.Exec(ctx, `INSERT INTO monitor_config (tenant_id) VALUES (app_tenant()) ON CONFLICT (tenant_id) DO NOTHING`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM monitor_config FOR UPDATE`); err != nil {
			return err
		}
		g, err := gastoTx(ctx, tx)
		if err != nil {
			return err
		}
		if g.TetoAtingido || g.HojeMicroUSD+previsto.ReservaMicroUSD > g.TetoMicroUSD {
			return tetoAtingido(g)
		}
		_, err = tx.Exec(ctx, `UPDATE monitor_envios SET lendo_desde = now(), lido_em = now(), reserva_microusd = $2 WHERE id = $1`, id, previsto.ReservaMicroUSD)
		return err
	})
	if err != nil {
		return MonitorEnvio{}, err
	}

	entrada := Entrada{Empresa: env.Empresa}
	if env.Tipo == "texto" {
		entrada.Texto = env.Texto
	} else {
		arqs, err := s.carregarAnexos(ctx, id)
		if err != nil {
			return MonitorEnvio{}, s.liberar(ctx, id, err)
		}
		for _, a := range arqs {
			b, err := s.arquivos.Get(ctx, a.Chave)
			if err != nil {
				return MonitorEnvio{}, s.liberar(ctx, id, err)
			}
			entrada.Anexos = append(entrada.Anexos, ai.Anexo{MediaType: a.Mime, Data: b})
		}
	}
	lc, cancel := context.WithTimeout(context.WithoutCancel(ctx), 150*time.Second)
	defer cancel()
	lei, errLeitura := s.leitor.Ler(lc, entrada)

	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		aviso := ""
		linhas := []MonitorLinha{}
		status := "rascunho"
		if errLeitura == nil {
			status = "lido"
			var err error
			if linhas, err = sugerir(ctx, tx, env.EmpresaID, lei.Linhas); err != nil {
				return err
			}
			if len(linhas) == 0 {
				aviso = "A IA não encontrou nenhum produto com preço neste encarte."
			}
		} else if e, ok := apperr.As(errLeitura); ok {
			aviso = e.Msg
		} else {
			slog.ErrorContext(ctx, "monitor de preços: falha na leitura por IA", "err", errLeitura)
			aviso = "A IA não respondeu agora. Tente novamente ou lance os preços manualmente."
		}
		raw, _ := json.Marshal(linhas)
		if _, err := tx.Exec(ctx, `UPDATE monitor_envios SET status = $2, linhas = $3, linhas_lidas = $4, provedor = $5, modelo = $6, tokens_entrada = $7, tokens_saida = $8,
			custo_microusd = custo_microusd + $9, aviso = $10, lendo_desde = NULL, reserva_microusd = 0 WHERE id = $1`, id, status, raw, len(linhas), lei.Provedor, lei.Modelo, lei.TokensEntrada, lei.TokensSaida, lei.CustoMicroUSD, aviso); err != nil {
			return err
		}
		if lei.CustoMicroUSD > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO monitor_gastos_ia (envio_id, custo_microusd) VALUES ($1, $2)`, id, lei.CustoMicroUSD); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "monitor_envio", id, "ler", map[string]any{"provedor_destino": previsto.Provedor, "provedor": lei.Provedor, "linhas": len(linhas), "custo_microusd": lei.CustoMicroUSD, "ok": errLeitura == nil})
	})
	if err != nil {
		return MonitorEnvio{}, err
	}
	if errLeitura != nil {
		if _, ok := apperr.As(errLeitura); ok {
			return MonitorEnvio{}, errLeitura
		}
		return MonitorEnvio{}, apperr.Conflict("A IA não respondeu agora. Tente novamente ou lance os preços manualmente.")
	}
	return s.Envio(ctx, id)
}

// previsao pergunta ao leitor o destino e o pior caso de custo, com o tipo e a quantidade das páginas já enviadas.
func (s *Service) previsao(ctx context.Context, tx pgx.Tx, env MonitorEnvio) (Previsto, error) {
	in := Entrada{Empresa: env.Empresa, Texto: env.Texto}
	rows, err := tx.Query(ctx, `SELECT mime FROM monitor_envio_arquivos WHERE envio_id = $1 ORDER BY ordem`, env.ID)
	if err != nil {
		return Previsto{}, err
	}
	mimes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return Previsto{}, err
	}
	if env.Tipo != "texto" {
		for _, m := range mimes {
			in.Anexos = append(in.Anexos, ai.Anexo{MediaType: m})
		}
	}
	return s.leitor.Previsao(in)
}

// liberar destrava o envio quando a leitura falhou antes de chamar a IA.
func (s *Service) liberar(ctx context.Context, id uuid.UUID, causa error) error {
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE monitor_envios SET lendo_desde = NULL, lido_em = NULL, reserva_microusd = 0 WHERE id = $1 AND custo_microusd = 0`, id)
		return err
	})
	return causa
}

// sugerir liga cada linha lida a um item: primeiro pela ligação lembrada (a mesma empresa e o mesmo nome já ligados antes), depois
// pela semelhança do nome com o cadastro. Quem confirma é a pessoa, na conferência.
func sugerir(ctx context.Context, tx pgx.Tx, empresa uuid.UUID, lidas []LinhaLida) ([]MonitorLinha, error) {
	out := make([]MonitorLinha, 0, len(lidas))
	for _, l := range lidas {
		x := MonitorLinha{Nome: l.Nome, Lido: l.Lido, PrecoCentavos: l.PrecoCentavos, Qtd: l.Qtd, Unidade: l.Unidade}
		norm := br.Normalize(l.Nome)
		var item uuid.UUID
		err := tx.QueryRow(ctx, `SELECT p.item_id FROM monitor_produtos p JOIN itens i ON i.id = p.item_id AND i.deleted_at IS NULL
			WHERE p.empresa_id = $1 AND p.nome_norm = $2 AND p.item_id IS NOT NULL`, empresa, norm).Scan(&item)
		switch {
		case err == nil:
			x.ItemID, x.Ligacao = &item, "lembrada"
		case err != pgx.ErrNoRows:
			return nil, err
		default:
			err = tx.QueryRow(ctx, `SELECT id FROM itens WHERE deleted_at IS NULL AND ativo AND NOT possui_variacoes AND word_similarity($1, busca) >= 0.6
				ORDER BY word_similarity($1, busca) DESC, nome LIMIT 1`, norm).Scan(&item)
			if err == nil {
				x.ItemID, x.Ligacao = &item, "sugerida"
			} else if err != pgx.ErrNoRows {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

const maxLinhas = 300

// unidadeComparavel diz se o preço entra no ranking: em "un" sim; em kg, litro, caixa etc. só se a pessoa informou quantas unidades
// vêm na embalagem (qtd >= 2). Sem isso o preço é da embalagem inteira e compará-lo com o nosso, por unidade, daria um ranking errado.
func unidadeComparavel(unidade string, qtd int) bool {
	return unidade == "un" || qtd >= 2
}

// Gravar transforma as linhas conferidas em preços. Vale para um envio lido pela IA e para o lançamento à mão (tipo manual).
func (s *Service) Gravar(ctx context.Context, id uuid.UUID, in MonitorGravarIn) (MonitorEnvio, error) {
	if err := perms.Require(ctx, PermCriar); err != nil {
		return MonitorEnvio{}, err
	}
	f := apperr.Fields{}
	if len(in.Linhas) == 0 {
		return MonitorEnvio{}, apperr.InvalidMsg("Marque ao menos uma linha para gravar.")
	}
	if len(in.Linhas) > maxLinhas {
		return MonitorEnvio{}, apperr.InvalidMsg("Grave no máximo 300 linhas por vez.")
	}
	for i, l := range in.Linhas {
		c := fmt.Sprintf("linhas.%d.", i)
		if strings.TrimSpace(l.Nome) == "" || len([]rune(l.Nome)) > 200 {
			f.Add(c+"nome", "Informe o nome do produto.")
		}
		if l.PrecoCentavos < 1 || l.PrecoCentavos > 100_000_000 {
			f.Add(c+"preco_centavos", num.MsgPrecoPositivo)
		}
		if l.Qtd < 1 || l.Qtd > 1000 {
			f.Add(c+"qtd", "A quantidade vai de 1 a 1000.")
		}
		if len(l.Unidade) > 12 {
			f.Add(c+"unidade", "Unidade muito longa.")
		}
	}
	if err := f.Err(); err != nil {
		return MonitorEnvio{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		env, err := lerEnvio(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if env.Status == "gravado" || env.Status == "descartado" || (env.Status == "rascunho" && env.Tipo != "manual") {
			return apperr.Conflict("Este envio não está aguardando conferência.")
		}
		var itens []uuid.UUID
		for _, l := range in.Linhas {
			if l.ItemID != nil {
				itens = append(itens, *l.ItemID)
			}
		}
		if err := confere(ctx, tx, f, "linhas", "itens", itens...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		observado := hoje()
		var ate *time.Time
		if env.ValidoDe != "" {
			observado = br.DataISOOu(env.ValidoDe, time.Time{})
		}
		if env.ValidoAte != "" {
			t := br.DataISOOu(env.ValidoAte, time.Time{})
			ate = &t
		}
		origem := "ia"
		if env.Tipo == "manual" {
			origem = "manual"
		}
		for _, l := range in.Linhas {
			nome := texto.Espacos(l.Nome)
			un := strings.ToLower(strings.TrimSpace(l.Unidade))
			if un == "" {
				un = "un"
			}
			comparavel := unidadeComparavel(un, l.Qtd)
			var pid uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO monitor_produtos (empresa_id, nome, nome_norm, item_id) VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id, empresa_id, nome_norm) DO UPDATE SET nome = EXCLUDED.nome, item_id = COALESCE(EXCLUDED.item_id, monitor_produtos.item_id)
				RETURNING id`, env.EmpresaID, nome, br.Normalize(nome), l.ItemID).Scan(&pid); err != nil {
				return err
			}
			unit := max((l.PrecoCentavos+int64(l.Qtd)/2)/int64(l.Qtd), 1)
			if _, err := tx.Exec(ctx, `INSERT INTO monitor_precos (envio_id, empresa_id, produto_id, preco_centavos, preco_lido_centavos, qtd, unidade, texto_lido, origem, observado_em, valido_ate, comparavel)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, id, env.EmpresaID, pid, unit, l.PrecoCentavos, l.Qtd, un, strings.TrimSpace(l.Lido), origem, observado, ate, comparavel); err != nil {
				return err
			}
		}
		lidas := env.LinhasLidas
		if env.Tipo == "manual" {
			lidas = len(in.Linhas)
		}
		if _, err := tx.Exec(ctx, `UPDATE monitor_envios SET status = 'gravado', linhas = '[]', linhas_lidas = $2, linhas_gravadas = $3, gravado_em = now() WHERE id = $1`, id, lidas, len(in.Linhas)); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "monitor_envio", id, "gravar", map[string]any{"linhas": len(in.Linhas), "lidas": lidas})
	})
	if err != nil {
		return MonitorEnvio{}, err
	}
	return s.Envio(ctx, id)
}

// ErrIDInvalido é o erro de um id (uuid) mal escrito numa ferramenta.
var ErrIDInvalido = apperr.InvalidMsg("O id informado não é válido.")
