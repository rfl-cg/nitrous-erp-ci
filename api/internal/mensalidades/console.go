package mensalidades

// O que o console (72C e 72D) pede ao motor. As listas e os números o console lê direto das tabelas (plataforma_assinaturas e
// plataforma_faturas, papel sys); o que muda dinheiro, acesso ou o provedor passa por aqui. Cortesia é a liberação manual que já existe e
// a troca de plano é a rota de empresas que já existe: depois delas, chame Reavaliar.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/eventos"
)

func (s *Service) exigirLigada() error {
	if !s.Ligada() {
		return apperr.Conflict("A cobrança das mensalidades não está ativada.")
	}
	return nil
}

func campo(nome, msg string) error {
	f := apperr.Fields{}
	f.Add(nome, msg)
	return f.Err()
}

// dinheiro lê um valor positivo com até duas casas («149.90»).
func dinheiro(nome, texto string) (decimal.Decimal, error) {
	v, err := decimal.NewFromString(strings.TrimSpace(texto))
	if err != nil || !v.IsPositive() || !v.Equal(v.Round(2)) || v.GreaterThan(decimal.NewFromInt(1_000_000)) {
		return decimal.Zero, campo(nome, "Informe um valor maior que zero, com até duas casas.")
	}
	return v, nil
}

func (s *Service) fatura(ctx context.Context, id uuid.UUID) (*fatura, error) {
	var f *fatura
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { f, e = umaFatura(ctx, tx, id); return }); err != nil {
		return nil, err
	}
	if f == nil {
		return nil, apperr.NotFound("Fatura")
	}
	return f, nil
}

func (s *Service) publicada(ctx context.Context, id uuid.UUID) (FaturaMensalidade, error) {
	f, err := s.fatura(ctx, id)
	if err != nil {
		return FaturaMensalidade{}, err
	}
	return f.publica(), nil
}

// Avulsa cria uma cobrança fora do ciclo, para uma empresa com assinatura.
func (s *Service) Avulsa(ctx context.Context, in NovaFaturaAvulsa, ato Ato) (FaturaMensalidade, error) {
	if err := s.exigirLigada(); err != nil {
		return FaturaMensalidade{}, err
	}
	empresa, err := uuid.Parse(in.Empresa)
	if err != nil {
		return FaturaMensalidade{}, campo("empresa", "Escolha uma empresa.")
	}
	valor, err := dinheiro("valor", in.Valor)
	if err != nil {
		return FaturaMensalidade{}, err
	}
	venc, err := time.Parse("2006-01-02", in.Vencimento)
	if err != nil || venc.Before(s.hoje()) {
		return FaturaMensalidade{}, campo("vencimento", "Informe uma data de hoje em diante.")
	}
	descricao := strings.TrimSpace(in.Descricao)
	if n := len([]rune(descricao)); n < 3 || n > 200 {
		return FaturaMensalidade{}, campo("descricao", "Informe a descrição, com 3 a 200 caracteres.")
	}
	id := uuid.Must(uuid.NewV7())
	err = s.mudarEmpresa(ctx, empresa, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		if a == nil {
			return nil, apperr.Conflict("A empresa não possui assinatura.")
		}
		if _, err := inserirFatura(ctx, tx, &fatura{ID: id, Empresa: empresa, Tipo: TipoAvulsa, Descricao: descricao, Estado: FaturaAEnviar,
			Competencia: s.hoje(), ValorCheio: valor, Valor: valor, Vencimento: diaUtil(venc)}); err != nil {
			return nil, err
		}
		return nil, ato.Auditar(ctx, tx)
	})
	if err != nil {
		return FaturaMensalidade{}, err
	}
	s.enviarPendentes(ctx, empresa)
	return s.publicada(ctx, id)
}

// Reenviar manda de novo o aviso da fatura aberta («Cobrar agora» e «Segunda via»).
func (s *Service) Reenviar(ctx context.Context, id uuid.UUID, ato Ato) (FaturaMensalidade, error) {
	if err := s.exigirLigada(); err != nil {
		return FaturaMensalidade{}, err
	}
	f, err := s.fatura(ctx, id)
	if err != nil {
		return FaturaMensalidade{}, err
	}
	if !f.aberta() {
		return FaturaMensalidade{}, apperr.Conflict("A fatura não está em aberto.")
	}
	if f.Estado == FaturaAEnviar {
		if err := s.enviar(ctx, id); err != nil {
			return FaturaMensalidade{}, apperr.Conflict("O Asaas não respondeu. Tente novamente em instantes.")
		}
		if f, err = s.fatura(ctx, id); err != nil {
			return FaturaMensalidade{}, err
		}
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return ato.Auditar(ctx, tx) }); err != nil {
		return FaturaMensalidade{}, err
	}
	evento, passo := eventos.MensalidadeAVencer, passoAntes
	if hoje := s.hoje(); !f.Vencimento.After(hoje) {
		evento, passo = eventos.MensalidadeVencida, passoDepois
		if f.Vencimento.Equal(hoje) {
			passo = passoVencimento
		}
	}
	s.avisar(ctx, []aviso{{empresa: f.Empresa, evento: evento, passo: passo, fatura: f}})
	return f.publica(), nil
}

// CancelarFatura exclui a cobrança não paga no provedor e marca a fatura.
func (s *Service) CancelarFatura(ctx context.Context, id uuid.UUID, ato Ato) (FaturaMensalidade, error) {
	if err := s.exigirLigada(); err != nil {
		return FaturaMensalidade{}, err
	}
	f, err := s.fatura(ctx, id)
	if err != nil {
		return FaturaMensalidade{}, err
	}
	var canceladas []*fatura
	err = s.mudarEmpresa(ctx, f.Empresa, func(tx pgx.Tx, _ *assinatura) ([]aviso, error) {
		var err error
		if canceladas, err = cancelarAbertas(ctx, tx, f.Empresa, func(x *fatura) bool { return x.ID == id }); err != nil {
			return nil, err
		}
		if len(canceladas) == 0 {
			return nil, apperr.Conflict("A fatura não está em aberto.")
		}
		return nil, ato.Auditar(ctx, tx)
	})
	if err != nil {
		return FaturaMensalidade{}, err
	}
	s.cancelarNoProvedor(ctx, canceladas)
	return s.publicada(ctx, id)
}

// Estornar devolve total ou parte (R19). Não muda o acesso. O valor pedido fica reservado antes da chamada: um segundo pedido não devolve
// duas vezes.
func (s *Service) Estornar(ctx context.Context, id uuid.UUID, in EntradaEstornoMensalidade, ato Ato) (EstornoMensalidade, error) {
	var out EstornoMensalidade
	if err := s.exigirLigada(); err != nil {
		return out, err
	}
	antes, err := s.fatura(ctx, id)
	if err != nil {
		return out, err
	}
	var valor decimal.Decimal
	var pedido *fatura
	err = s.mudarEmpresa(ctx, antes.Empresa, func(tx pgx.Tx, _ *assinatura) ([]aviso, error) {
		f, err := umaFatura(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if f.Estado != FaturaPaga || f.Externo == "" {
			return nil, apperr.Conflict("Somente uma fatura paga pode ser estornada.")
		}
		resta := f.Valor.Sub(f.Estornado).Sub(f.EstornoPendente)
		valor = resta
		if strings.TrimSpace(in.Valor) != "" {
			if valor, err = dinheiro("valor", in.Valor); err != nil {
				return nil, err
			}
		}
		if !resta.IsPositive() || valor.GreaterThan(resta) {
			return nil, campo("valor", "O valor ultrapassa o que ainda pode ser estornado.")
		}
		if f.Forma == asaas.FormaBoleto && !valor.Equal(f.Valor) {
			return nil, campo("valor", "Pagamento por boleto só permite o estorno total.")
		}
		f.EstornoPendente = f.EstornoPendente.Add(valor)
		pedido = f
		if err := gravarFatura(ctx, tx, f); err != nil {
			return nil, err
		}
		return nil, ato.Auditar(ctx, tx)
	})
	if err != nil {
		return out, err
	}
	var c asaas.Cobranca
	var endereco string
	if pedido.Forma == asaas.FormaBoleto {
		endereco, err = s.asaas.EstornarBoleto(ctx, pedido.Externo)
		endereco = asaas.LinkSeguro(endereco)
	} else {
		parcial := valor
		if valor.Equal(pedido.Valor) {
			parcial = decimal.Zero // total
		}
		c, err = s.asaas.Estornar(ctx, pedido.Externo, parcial)
	}
	if err != nil {
		if asaas.Incerto(err) { // pode ter sido atendido: fica reservado até a conciliação
			return out, apperr.Conflict("O Asaas não confirmou o estorno. Confira a fatura antes de pedir novamente.")
		}
		var recusa *asaas.ErroAPI
		if e := s.liberarReserva(ctx, id, valor); e != nil {
			return out, e
		}
		if errors.As(err, &recusa) {
			return out, apperr.Conflict("O Asaas recusou o estorno. Verifique o saldo e a situação da cobrança.")
		}
		return out, apperr.Conflict("Não foi possível pedir o estorno agora. Tente novamente em instantes.")
	}
	if endereco != "" {
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE plataforma_faturas SET estorno_url = $2, versao = versao + 1, atualizada_em = now() WHERE id = $1`, id, endereco)
			return err
		}); err != nil {
			return out, err
		}
	} else if c.ID != "" {
		if _, err := s.aplicar(ctx, id, c); err != nil {
			return out, err
		}
	}
	depois, err := s.fatura(ctx, id)
	if err != nil {
		return out, err
	}
	return EstornoMensalidade{Fatura: depois.publica(), Concluido: depois.Estornado.GreaterThanOrEqual(antes.Estornado.Add(valor)), Endereco: endereco}, nil
}

func (s *Service) liberarReserva(ctx context.Context, id uuid.UUID, valor decimal.Decimal) error {
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_faturas SET estorno_pendente = greatest(0, estorno_pendente - $2), versao = versao + 1,
			atualizada_em = now() WHERE id = $1`, id, valor)
		return err
	})
}

// DarDesconto grava o desconto do dono, que vale nas próximas faturas.
func (s *Service) DarDesconto(ctx context.Context, empresa uuid.UUID, in DescontoAssinatura, ato Ato) error {
	if err := s.exigirLigada(); err != nil {
		return err
	}
	var pct, val decimal.NullDecimal
	var ate *time.Time
	switch {
	case in.Percentual != "" && in.Valor != "":
		return campo("valor", "Informe o desconto em percentual ou em valor, não os dois.")
	case in.Percentual != "":
		v, err := decimal.NewFromString(in.Percentual)
		if err != nil || !v.IsPositive() || v.GreaterThan(decimal.NewFromInt(100)) {
			return campo("percentual", "Informe um percentual de 0,01 a 100.")
		}
		pct = decimal.NewNullDecimal(v)
	case in.Valor != "":
		v, err := dinheiro("valor", in.Valor)
		if err != nil {
			return err
		}
		val = decimal.NewNullDecimal(v)
	}
	if in.Ate != "" && (pct.Valid || val.Valid) {
		t, err := time.Parse("2006-01-02", in.Ate)
		if err != nil || t.Before(s.hoje()) {
			return campo("ate", "Informe uma data de hoje em diante.")
		}
		ate = &t
	}
	return s.mudarEmpresa(ctx, empresa, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		if a == nil {
			return nil, apperr.Conflict("A empresa não possui assinatura.")
		}
		a.DescontoPct, a.DescontoValor, a.DescontoAte = pct, val, ate
		return nil, ato.Auditar(ctx, tx)
	})
}

// Conferir concilia agora as faturas da empresa com o provedor (R24).
func (s *Service) Conferir(ctx context.Context, empresa uuid.UUID, ato Ato) (ConferenciaCobranca, error) {
	if err := s.exigirLigada(); err != nil {
		return ConferenciaCobranca{}, err
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return ato.Auditar(ctx, tx) }); err != nil {
		return ConferenciaCobranca{}, err
	}
	o, err := s.Conciliar(ctx, empresa, true)
	if err != nil && !errors.Is(err, asaas.ErrLimite) {
		return o, apperr.Conflict("O Asaas não respondeu. Tente novamente em instantes.")
	}
	return o, s.Reavaliar(ctx, empresa)
}

// Estado é a faixa de estado do console. Só nomes de variáveis, nunca valores.
func (s *Service) Estado(ctx context.Context) (EstadoCobranca, error) {
	o := EstadoCobranca{Modo: "desligada", VariaveisFaltam: append([]string{}, s.cfg.Faltam...), Simulada: s.cfg.Simulada}
	if s.Ligada() {
		o.Modo = s.cfg.Modo
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM plataforma_cobranca_eventos WHERE estado = 'erro'),
				(SELECT count(*) FROM plataforma_faturas WHERE divergencia <> ''),
				(SELECT max(recebido_em) FROM plataforma_cobranca_eventos)`).Scan(&o.EventosComErro, &o.Divergencias, &o.UltimoAvisoEm)
	})
	return o, err
}

// LerRegua devolve a régua gravada em plataforma_config, ou a padrão (tx do papel sys).
func (s *Service) LerRegua(ctx context.Context, tx pgx.Tx) (ReguaCobranca, error) {
	return lerRegua(ctx, tx)
}

// GravarRegua valida e grava a régua; o console audita na mesma transação.
func (s *Service) GravarRegua(ctx context.Context, tx pgx.Tx, r ReguaCobranca) error {
	if err := r.validar(); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2)
		ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chaveRegua, string(b))
	return err
}

// Competencia calcula o preço de uma competência (AAAA-MM-DD) com cupons e desconto vigentes (R17), em tx do papel sys.
func (s *Service) Competencia(ctx context.Context, tx pgx.Tx, empresa uuid.UUID, competencia string) (ValorCompetencia, error) {
	o := ValorCompetencia{Cheio: "0.00", Desconto: "0.00", Valor: "0.00"}
	comp, err := time.Parse("2006-01-02", competencia)
	if err != nil {
		return o, campo("competencia", "Competência inválida.")
	}
	a, err := lerAssinatura(ctx, tx, empresa)
	if err != nil || a == nil {
		return o, err
	}
	p, err := precificar(ctx, tx, a, a.Ciclo, a.Valor, a.Adicionais, comp)
	if err != nil {
		return o, err
	}
	o.Cheio, o.Desconto, o.Valor = p.cheio.StringFixed(2), p.desconto.StringFixed(2), p.valor.StringFixed(2)
	if p.cupom != nil {
		o.CupomUso = p.cupom.String()
	}
	return o, nil
}
