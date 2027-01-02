package mensalidades

// Geração e envio das faturas (R23): a fatura é gravada antes («a_enviar», com externalReference = id dela) e só então vai ao Asaas; antes de
// repetir o POST, consulta-se pela referência. Uma resposta perdida não vira segunda cobrança.

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// gerarMensalidade cria a fatura do período que começa em a.Proximo (aplicando a mudança agendada que já valha) e avança a assinatura.
// Roda na transação sys com a empresa travada; quem chama grava a assinatura e envia depois.
func (s *Service) gerarMensalidade(ctx context.Context, tx pgx.Tx, a *assinatura, vencimento time.Time) ([]aviso, error) {
	if a.Proximo == nil {
		return nil, nil
	}
	inicio := *a.Proximo
	ciclo, valor, ad := a.Ciclo, a.Valor, a.Adicionais
	dia := a.DiaCiclo
	if m := a.Mudanca; m != nil && !inicio.Before(m.ValeEm) {
		ciclo, valor, ad = m.Ciclo, m.Valor, m.Adicionais
	}
	p, err := precificar(ctx, tx, a, ciclo, valor, ad, inicio)
	if err != nil {
		return nil, err
	}
	prox := somarMeses(inicio, mesesDoCiclo(ciclo), dia)
	avancar := func() { a.InicioPeriodo, a.Proximo = &inicio, &prox }
	if p.liberada { // liberação sem pagamento: o período passa sem fatura
		avancar()
		return nil, nil
	}
	fim := prox.AddDate(0, 0, -1)
	f := &fatura{ID: uuid.Must(uuid.NewV7()), Empresa: a.Empresa, Tipo: TipoMensalidade, Descricao: descricaoDoPeriodo(ciclo, inicio, fim),
		Estado: FaturaAEnviar, Competencia: inicio, PeriodoFim: &fim, ValorCheio: p.cheio, Desconto: p.desconto, Valor: p.valor,
		Vencimento: diaUtil(vencimento), Cupom: p.cupom, Avisos: map[string]string{}}
	if !p.valor.IsPositive() {
		f.Estado = FaturaIsenta
	}
	criada, err := inserirFatura(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	avancar()
	if criada && f.Estado == FaturaIsenta {
		return s.pagarTx(ctx, tx, a, f)
	}
	return nil, nil
}

func descricaoDoPeriodo(ciclo string, inicio, fim time.Time) string {
	nome := "Mensalidade"
	if ciclo == CicloAnual {
		nome = "Anuidade"
	}
	return nome + " do Nitrous ERP, de " + br.DataBRDe(inicio) + " a " + br.DataBRDe(fim)
}

// cliente é o cadastro da empresa no Asaas (um por empresa, R23): o guardado, o achado pela referência ou um novo.
func (s *Service) cliente(ctx context.Context, empresa uuid.UUID) (string, error) {
	var guardado string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		a, err := lerAssinatura(ctx, tx, empresa)
		if a != nil {
			guardado = a.Cliente
		}
		return err
	})
	if err != nil || guardado != "" {
		return guardado, err
	}
	dados, err := s.dadosDeCobranca(ctx, empresa)
	if err != nil {
		return "", err
	}
	achados, err := s.asaas.BuscarClientes(ctx, dados.CpfCnpj)
	if err != nil {
		return "", err
	}
	id := ""
	if i := slices.IndexFunc(achados, func(c asaas.ClienteExterno) bool { return c.ReferenciaExterna == empresa.String() }); i >= 0 {
		id = achados[i].ID
	} else {
		c, err := s.asaas.CriarCliente(ctx, dados)
		if err != nil {
			return "", err
		}
		id = c.ID
	}
	return id, s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_assinaturas SET cliente_externo = $2 WHERE empresa_id = $1 AND cliente_externo IS NULL`, empresa, id)
		return err
	})
}

var errSemDocumento = errors.New("empresa sem CNPJ ou CPF para cobrança")

// dadosDeCobranca são os únicos dados que vão ao Asaas (LGPD): nome, CNPJ ou CPF, e-mail e telefone de cobrança.
func (s *Service) dadosDeCobranca(ctx context.Context, empresa uuid.UUID) (asaas.NovoClienteExterno, error) {
	c := daEmpresa(ctx, empresa)
	d := asaas.NovoClienteExterno{ReferenciaExterna: empresa.String(), SemAvisosDoProvedor: true}
	err := s.db.Tx(c, func(tx pgx.Tx) error {
		var doc string
		err := tx.QueryRow(c, `SELECT coalesce(nullif(razao_social, ''), nome), regexp_replace(upper(coalesce(cnpj, '')), '[^0-9A-Z]', '', 'g')
			FROM lojas WHERE ativo AND coalesce(cnpj, '') <> '' ORDER BY created_at, id LIMIT 1`).Scan(&d.Nome, &doc)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSemDocumento
		}
		if err != nil {
			return err
		}
		d.CpfCnpj = doc
		para, err := responsaveis(c, tx, empresa)
		if err == nil && len(para) > 0 {
			slices.Sort(para)
			d.Email = para[0]
		}
		return err
	})
	return d, err
}

// enviar manda ao Asaas uma fatura «a_enviar». Sem resposta, ela continua «a_enviar» e a rotina tenta de novo. Uma de cada vez: duas
// chamadas simultâneas poderiam criar duas cobranças.
func (s *Service) enviar(ctx context.Context, id uuid.UUID) error {
	s.envio.Lock()
	defer s.envio.Unlock()
	var f *fatura
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { f, e = umaFatura(ctx, tx, id); return }); err != nil {
		return err
	}
	if f == nil || f.Estado != FaturaAEnviar {
		return nil
	}
	cli, err := s.cliente(ctx, f.Empresa)
	if err != nil {
		return err
	}
	achadas, _, err := s.asaas.ListarCobrancas(ctx, asaas.Filtro{ReferenciaExterna: f.ID.String()})
	if err != nil {
		return err
	}
	var c asaas.Cobranca
	if i := slices.IndexFunc(achadas, func(x asaas.Cobranca) bool { return !x.Excluida }); i >= 0 {
		c = achadas[i]
	} else {
		venc := f.Vencimento
		if hoje := s.hoje(); venc.Before(hoje) { // envio atrasado por falha: o prazo é a favor de quem paga
			venc = diaUtil(hoje)
		}
		c, err = s.asaas.CriarCobranca(ctx, asaas.NovaCobranca{Cliente: cli, Forma: asaas.FormaLivre, Valor: num.JSONNumber(f.Valor),
			Vencimento: data(venc), ReferenciaExterna: f.ID.String(), Descricao: f.Descricao})
		if err != nil {
			return err
		}
	}
	sobrou := false
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := travarEmpresa(ctx, tx, f.Empresa); err != nil {
			return err
		}
		f, err := umaFatura(ctx, tx, id)
		if err != nil {
			return err
		}
		if f == nil || f.Estado != FaturaAEnviar { // cancelada enquanto o pedido ia
			sobrou = f == nil || f.Estado == FaturaCancelada
			return nil
		}
		f.Estado, f.Externo, f.Link, f.LinkBoleto = FaturaAberta, c.ID, asaas.LinkSeguro(c.Link), asaas.LinkSeguro(c.LinkBoleto)
		if v, err := time.Parse("2006-01-02", c.Vencimento); err == nil {
			f.Vencimento = v
		}
		return gravarFatura(ctx, tx, f)
	})
	if err == nil && sobrou {
		err = s.asaas.ExcluirCobranca(ctx, c.ID)
	}
	return err
}

// enviarPendentes manda as faturas «a_enviar» (de uma empresa ou de todas) e avisa o dono pelo registro quando falha.
func (s *Service) enviarPendentes(ctx context.Context, empresa uuid.UUID) {
	var ids []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM plataforma_faturas WHERE estado = 'a_enviar' AND ($1::uuid IS NULL OR empresa_id = $1)
			ORDER BY criada_em LIMIT 200`, uuidOpc(empresa))
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "cobrança: faturas a enviar", "err", err)
		return
	}
	for _, id := range ids {
		if err := s.enviar(ctx, id); err != nil {
			slog.ErrorContext(ctx, "cobrança: fatura não enviada", "fatura", id, "err", err)
			if errors.Is(err, asaas.ErrLimite) {
				return
			}
		}
	}
}

func uuidOpc(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// cancelarNoProvedor exclui no Asaas as cobranças das faturas já marcadas como canceladas. Falha fica marcada para a conciliação.
func (s *Service) cancelarNoProvedor(ctx context.Context, fs []*fatura) {
	for _, f := range fs {
		if f.Externo == "" {
			continue
		}
		if err := s.asaas.ExcluirCobranca(ctx, f.Externo); err != nil {
			slog.ErrorContext(ctx, "cobrança: cobrança não excluída no provedor", "fatura", f.ID, "err", err)
			f.Divergencia = "exclusao_pendente"
			if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return gravarFatura(ctx, tx, f) }); err != nil {
				slog.ErrorContext(ctx, "cobrança: divergência não gravada", "err", err)
			}
		}
	}
}

// cancelarAbertas marca como canceladas as faturas abertas que o filtro escolher e as devolve para excluir no provedor.
func cancelarAbertas(ctx context.Context, tx pgx.Tx, empresa uuid.UUID, escolhe func(*fatura) bool) ([]*fatura, error) {
	l, err := faturas(ctx, tx, `empresa_id = $1 AND `+abertas, empresa)
	if err != nil {
		return nil, err
	}
	out := []*fatura{}
	for _, f := range l {
		if !escolhe(f) {
			continue
		}
		f.Estado = FaturaCancelada
		if err := gravarFatura(ctx, tx, f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
