package agenda

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// AG-09b: a camada «Fiscal» mostra o vencimento do certificado digital de cada loja, o prazo para cancelar as notas autorizadas e o
// dia do próximo pacote do contador (só quando o envio automático está ligado). Somente leitura. As regras vêm dos módulos, injetadas
// por ComFiscal: o prazo de cancelar é o mesmo do motor de emissão (fiscal/notas) e o dia do pacote é o da configuração (fiscal/pacote).
// Sem a injeção (testes de unidade) a camada só mostra os certificados.

// PrazoCancelamento devolve o prazo de cancelamento normal de uma nota autorizada (modelo 55 ou 65, com a chave de acesso).
type PrazoCancelamento func(modelo int, chave string) time.Duration

// ProximoPacote devolve a próxima saída do pacote do contador (nil com o envio desligado).
type ProximoPacote func(ctx context.Context, tx pgx.Tx) (*pacote.ProximoEnvio, error)

type provedorFiscal struct {
	prazo  PrazoCancelamento
	pacote ProximoPacote
}

func (provedorFiscal) Camada() InfoCamada {
	return InfoCamada{CamadaFiscal, "Fiscal", "fiscal.notas.ver"}
}

// ComFiscal liga as regras do motor fiscal à camada «Fiscal» (substitui o provedor registrado no New).
func (s *Service) ComFiscal(prazo PrazoCancelamento, pacote ProximoPacote) *Service {
	s.Registrar(provedorFiscal{prazo: prazo, pacote: pacote})
	return s
}

// janelaNotas é quanto uma nota autorizada pode ter de idade para o prazo de cancelar ainda estar por vir (folga sobre a configuração).
const janelaNotas = 10 * 24 * time.Hour

func (p provedorFiscal) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	var out []AgendaItem
	certs, err := p.certificados(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	out = append(out, certs...)
	if p.prazo != nil {
		notas, err := p.notas(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, notas...)
	}
	if p.pacote != nil && perms.Has(ctx, "fiscal.pacote_contador") {
		prox, err := p.pacote(ctx, tx)
		if err != nil {
			return nil, err
		}
		if prox != nil && prox.Data >= f.De && prox.Data <= f.Ate {
			dia, _ := meiaNoite(prox.Data)
			ini, d := diaTodo(dia)
			out = append(out, AgendaItem{ID: "pacote_contador:" + prox.Mes, Tipo: "pacote_contador", Inicio: ini, DiaTodo: true, Dia: d,
				Titulo: "Pacote do contador de " + prox.MesNome, Subtitulo: "Ainda não gerado · geração neste dia, às 8h", Link: "/fiscal/nfe"})
		}
	}
	return out, nil
}

func (provedorFiscal) certificados(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.intervalo("(k.valido_ate AT TIME ZONE 'America/Sao_Paulo')::date", f)
	c.lojas("k.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT k.valido_ate, k.loja_id, l.nome, k.titular
		FROM fiscal_certificados k JOIN lojas l ON l.id = k.loja_id
		WHERE `+c.where()+` ORDER BY k.valido_ate LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var ate time.Time
		var loja uuid.UUID
		var nome, titular string
		if err := rows.Scan(&ate, &loja, &nome, &titular); err != nil {
			return nil, err
		}
		dia, _ := meiaNoite(br.DataEm(ate))
		ini, d := diaTodo(dia)
		out = append(out, AgendaItem{ID: "certificado:" + loja.String(), Tipo: "certificado_vence", Inicio: ini, DiaTodo: true, Dia: d, LojaID: &loja,
			Titulo: "Vence o certificado digital de " + nome, Subtitulo: titular, Link: "/fiscal/auxiliares?aba=certificado"})
	}
	return out, rows.Err()
}

func (p provedorFiscal) notas(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	ini, err := meiaNoite(f.De)
	if err != nil {
		return nil, nil
	}
	fim, err := meiaNoite(f.Ate)
	if err != nil {
		return nil, nil
	}
	fim = fim.AddDate(0, 0, 1)
	agora := time.Now()
	c := &consulta{}
	c.Raw("n.status = 'autorizada'")
	c.Raw("n.deleted_at IS NULL")
	c.Raw("n.autorizada_em BETWEEN " + c.Param(ini.Add(-janelaNotas)) + " AND " + c.Param(fim))
	c.lojas("n.loja_id", f)
	rows, err := tx.Query(ctx, `SELECT n.id, n.modelo::int, n.numero, n.loja_id, coalesce(n.chave, ''), n.autorizada_em
		FROM notas_fiscais n WHERE `+c.where()+` ORDER BY n.autorizada_em LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type nota struct {
		id     uuid.UUID
		modelo int
		numero int64
		loja   uuid.UUID
		limite time.Time
	}
	porGrupo := map[string][]nota{}
	var chaves []string
	for rows.Next() {
		var n nota
		var chave string
		var aut time.Time
		if err := rows.Scan(&n.id, &n.modelo, &n.numero, &n.loja, &chave, &aut); err != nil {
			return nil, err
		}
		n.limite = aut.Add(p.prazo(n.modelo, chave))
		if n.limite.Before(agora) || n.limite.Before(ini) || !n.limite.Before(fim) {
			continue
		}
		k := fmt.Sprintf("%d:%s", n.modelo, br.DataEm(n.limite))
		if _, ja := porGrupo[k]; !ja {
			chaves = append(chaves, k)
		}
		porGrupo[k] = append(porGrupo[k], n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []AgendaItem
	for _, k := range chaves {
		ns := porGrupo[k]
		n0 := ns[0]
		nome, rota := "NF-e", "/fiscal/nfe"
		if n0.modelo == 65 {
			nome, rota = "NFC-e", "/fiscal/nfce"
		}
		it := AgendaItem{Tipo: "nota_prazo_cancelar", Inicio: n0.limite, Dia: br.DataEm(n0.limite), Quantidade: len(ns)}
		if len(ns) == 1 {
			it.ID = "nota:" + n0.id.String() + ":prazo_cancelar"
			it.Titulo = fmt.Sprintf("Prazo para cancelar a %s nº %d", nome, n0.numero)
			it.Subtitulo = "Até " + n0.limite.In(br.Fuso).Format("15:04")
			it.Link = rota + "/" + n0.id.String()
			it.LojaID = &n0.loja
		} else {
			it.ID = fmt.Sprintf("notas_prazo_cancelar:%d:%s", n0.modelo, it.Dia)
			it.Titulo = fmt.Sprintf("Prazo para cancelar %d %ss", len(ns), nome)
			it.Subtitulo = "A partir de " + n0.limite.In(br.Fuso).Format("15:04")
			it.Link = rota
		}
		out = append(out, it)
	}
	return out, nil
}
