package rotas

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/fotocampo"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

const visitaCols = `v.id, v.pessoa_id, pe.nome, v.vendedor_id, f.nome, v.loja_id, v.rota_id, v.dia::text, v.checkin_em, v.status, v.motivo, v.distancia_m, v.precisao_m::float8, v.raio_m,
	v.lat::float8, v.lng::float8, v.ponto_apagado_em IS NOT NULL, v.justificativa, v.checklist, v.resultado, v.motivo_sem_pedido, v.proxima_visita::text,
	v.foto_key IS NOT NULL, v.ancora_pedida, coalesce(v.revisao, ''), v.revisao_obs, v.revisada_em,
	v.checkout_em, v.duracao_s, v.curta, v.nota, coalesce(v.pedido_id, ` + pedidoDaVisitaSQL + `)`

// o pedido da visita: o informado no check-out ou, sem ele, o último do vendedor neste cliente no dia da visita
const pedidoDaVisitaSQL = `CASE WHEN v.resultado = 'pedido' THEN (SELECT pd.id FROM pedidos pd WHERE pd.deleted_at IS NULL AND pd.cliente_id = v.pessoa_id AND (pd.vendedor_id = v.vendedor_id OR pd.vendedor_id IS NULL)
		AND timezone('America/Sao_Paulo', pd.created_at)::date = v.dia ORDER BY pd.created_at DESC LIMIT 1) END`

const visitaFrom = `FROM visitas v JOIN pessoas pe ON pe.id = v.pessoa_id JOIN funcionarios f ON f.id = v.vendedor_id`

func scanVisita(row pgx.Row) (VisitaRegistro, error) {
	var v VisitaRegistro
	var lista []byte
	var dur *int
	err := row.Scan(&v.ID, &v.ClienteID, &v.ClienteNome, &v.Vendedor.ID, &v.Vendedor.Nome, &v.LojaID, &v.RotaID, &v.Dia, &v.CheckinEm, &v.Status, &v.Motivo, &v.DistanciaM, &v.PrecisaoM, &v.RaioM,
		&v.Lat, &v.Lng, &v.PontoApagado, &v.Justificativa, &lista, &v.Resultado, &v.MotivoSemPedido, &v.ProximaVisita, &v.TemFoto, &v.AncoraPedida, &v.Revisao, &v.RevisaoObs, &v.RevisadaEm,
		&v.CheckoutEm, &dur, &v.Curta, &v.Nota, &v.PedidoID)
	if err != nil {
		return v, err
	}
	if dur != nil {
		m := (*dur + 30) / 60
		v.DuracaoMin = &m
	}
	v.Checklist = []ItemChecklist{}
	if len(lista) > 0 {
		if err := db.DecodificarJSON(lista, &v.Checklist, "visitas.checklist"); err != nil {
			return v, err
		}
	}
	return v, nil
}

// visitasWhere lista visitas com a condição dada (sobre o alias v); args começam em $1.
func visitasWhere(ctx context.Context, tx pgx.Tx, onde string, args []any, ordem string) ([]VisitaRegistro, error) {
	// x:ok sql: onde e ordem são literais passados pelos chamadores do pacote (todos constantes); valores em args
	rows, err := tx.Query(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE `+onde+` ORDER BY `+ordem+` LIMIT 1001`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VisitaRegistro{}
	for rows.Next() {
		v, err := scanVisita(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return db.TetoLista(ctx, "visitas", out, 1000), rows.Err()
}

// ---------- A rota do vendedor (Modo vendedor) ----------

// RotaDoCampo é o que o aparelho baixa de manhã: a rota de hoje (ou dos próximos dias) do vendedor, com tudo para trabalhar sem sinal.
func (s *Service) RotaDoCampo(ctx context.Context, data string, dias int) (RotaCampo, error) {
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return RotaCampo{}, err
	}
	f := apperr.Fields{}
	if data == "" {
		data = br.Hoje()
	}
	ini := dataValida(f, "data", data)
	if err := f.Err(); err != nil {
		return RotaCampo{}, err
	}
	if dias < 1 || dias > 14 {
		dias = 1
	}
	out := RotaCampo{Dias: []DiaCampo{}, Clientes360: []Cliente360{}, Execucao: []CampanhaExec{}, BaixadoEm: s.agora().UTC()}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		vend, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		out.LojaID = loja
		if out.Config, err = s.lerConfig(ctx, tx); err != nil {
			return err
		}
		for i := 0; i < dias; i++ {
			dia := ini.AddDate(0, 0, i).Format("2006-01-02")
			d := DiaCampo{Data: dia, Paradas: []ParadaRotaVisita{}, Visitas: []VisitaRegistro{}}
			var b rotaBase
			switch err := b.scan(tx.QueryRow(ctx, `SELECT `+rotaCols+` FROM rotas_visita r JOIN funcionarios f ON f.id = r.vendedor_id
				WHERE r.loja_id = $1 AND r.vendedor_id = $2 AND r.data = $3 AND r.cancelada_em IS NULL`, loja, vend, dia)); err {
			case nil:
				id := b.id
				d.RotaID, d.Nome = &id, b.nome
				if d.Paradas, err = paradasDe(ctx, tx, b.id, b, out.Config.RaioPadraoM); err != nil {
					return err
				}
				if authctx.Atual(ctx).Can("prospeccao.ver") {
					rows, err := tx.Query(ctx, `SELECT id,nome,visitado_em IS NOT NULL FROM prospeccoes
							WHERE rota_id=$1 AND vendedor_id=$2 AND NOT sem_interesse AND cliente_id IS NULL ORDER BY criado_em,id`, b.id, vend)
					if err != nil {
						return err
					}
					d.Prospeccoes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ParadaProspeccao])
					if err != nil {
						return err
					}
				}
			case pgx.ErrNoRows:
			default:
				return err
			}
			if d.Visitas, err = visitasWhere(ctx, tx, `v.vendedor_id = $1 AND v.loja_id = $2 AND v.dia = $3::date`, []any{vend, loja, dia}, "v.checkin_em"); err != nil {
				return err
			}
			out.Dias = append(out.Dias, d)
		}
		if out.Clientes360, err = s.clientes360Do(ctx, tx, out.Dias); err != nil {
			return err
		}
		out.Execucao, err = s.lerCampanhas(ctx, tx, true, nil)
		return err
	})
	return out, err
}

// ---------- Check-in ----------

// os limites da foto moram em platform/fotocampo (a assinatura do pedido usa os mesmos)
const (
	prefixoJPEG  = fotocampo.PrefixoJPEG
	maxFotoBytes = fotocampo.MaxBytes
)

const (
	// a posição que vale para definir o ponto do cliente tem de ser boa: até 50 m de precisão
	precisaoAncoraM = 50.0
)

var jpegMagic = fotocampo.JPEGMagic

func (in VisitaInput) validar() (foto []byte, err error) {
	f := apperr.Fields{}
	if in.ID == uuid.Nil {
		f.Add("id", "Identificador inválido.") // com o id zerado, a segunda visita «já existia» e sumia
	}
	if (in.Lat == nil) != (in.Lng == nil) {
		f.Add("lat", "Informe latitude e longitude juntas.")
	}
	if in.Lat != nil && in.Lng != nil && !(Ponto{*in.Lat, *in.Lng}).valido() {
		f.Add("lat", "O ponto do GPS não é válido.")
	}
	if in.CheckoutEm != nil && in.Resultado == "em_andamento" {
		f.Add("resultado", "Com check-out, diga se houve pedido.")
	}
	if in.Resultado == "sem_pedido" && strings.TrimSpace(in.MotivoSemPedido) == "" {
		f.Add("motivo_sem_pedido", "Diga por que não houve pedido.")
	}
	for _, c := range in.Checklist {
		if len([]rune(c.Texto)) > 80 {
			f.Add("checklist", "Cada item pode ter até 80 caracteres.")
		}
	}
	if in.ProximaVisita != nil {
		dataValida(f, "proxima_visita", *in.ProximaVisita)
	}
	foto, fotoErr := DecodificarFotoFachada(in.Foto)
	if fotoErr != "" {
		f.Add("foto", fotoErr)
	}
	return foto, f.Err()
}

// DecodificarFotoFachada valida o JPEG reduzido pelo Modo vendedor.
func DecodificarFotoFachada(foto string) ([]byte, string) { return fotocampo.DecodificarJPEG(foto) }

// avaliar aplica a regra da prova de visita. Ela MARCA, nunca bloqueia (bloquear ensinaria a burlar): fora do raio, GPS impreciso,
// sem GPS ou sem ponto do cliente a visita é registrada como «contestada» e o gestor decide.
func avaliar(in VisitaInput, a *AncoraCliente, cfg ConfigRotasVisita) (status, motivo string, dist *int, raio int, definir bool) {
	raio = cfg.RaioPadraoM
	if a != nil {
		raio = a.RaioEfetivoM
	}
	if in.Lat == nil || in.Lng == nil {
		return "contestada", "sem_gps", nil, raio, false
	}
	eu := Ponto{*in.Lat, *in.Lng}
	boaParaAncora := in.PrecisaoM != nil && *in.PrecisaoM <= math.Min(precisaoAncoraM, float64(cfg.PrecisaoMaxM))
	if a == nil {
		if in.DefinirAncora && boaParaAncora {
			return "contestada", "ancora_nova", nil, raio, true
		}
		return "contestada", "sem_ancora", nil, raio, false
	}
	d := int(math.Round(DistanciaM(eu, Ponto{a.Lat, a.Lng})))
	dist = &d
	switch {
	case in.PrecisaoM == nil || *in.PrecisaoM > float64(cfg.PrecisaoMaxM):
		return "contestada", "gps_impreciso", dist, raio, false
	case d > raio:
		if in.DefinirAncora && boaParaAncora && a.Origem == "geocodificada" {
			return "contestada", "ancora_corrigida", dist, raio, true
		}
		return "contestada", "fora_do_raio", dist, raio, false
	}
	return "normal", "", dist, raio, false
}

// RegistrarVisita grava o check-in (e o resultado da visita) feito pelo vendedor. É idempotente: o id nasce no aparelho e a
// Idempotency-Key repete a mesma resposta; reenviar depois de dias sem sinal não duplica nada.
func (s *Service) RegistrarVisita(ctx context.Context, in VisitaInput) (VisitaRegistro, error) {
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return VisitaRegistro{}, err
	}
	foto, err := in.validar()
	if err != nil {
		return VisitaRegistro{}, err
	}
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (VisitaRegistro, error) {
		return s.gravarVisita(ctx, tx, in, foto)
	})
	return out, err
}

func (s *Service) gravarVisita(ctx context.Context, tx pgx.Tx, in VisitaInput, foto []byte) (VisitaRegistro, error) {
	vend, _, err := vendedorDoPrincipal(ctx, tx)
	if err != nil {
		return VisitaRegistro{}, err
	}
	p := authctx.Atual(ctx)
	loja := p.LojaID
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return VisitaRegistro{}, err
	}
	// o mesmo id já gravado (reenvio com outra chave): devolve o que existe, se é deste vendedor
	if v, err := scanVisita(tx.QueryRow(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE v.id = $1`, in.ID)); err == nil {
		if v.Vendedor.ID != vend {
			return VisitaRegistro{}, apperr.Conflict("Este identificador de visita já foi usado.")
		}
		return v, nil
	} else if err != pgx.ErrNoRows {
		return VisitaRegistro{}, err
	}
	f := apperr.Fields{}
	if err := confere(ctx, tx, f, "cliente_id", "clientes", in.ClienteID); err != nil {
		return VisitaRegistro{}, err
	}
	if err := f.Err(); err != nil {
		return VisitaRegistro{}, err
	}
	cfg, err := s.lerConfig(ctx, tx)
	if err != nil {
		return VisitaRegistro{}, err
	}
	agora := s.agora()
	quando := in.CheckinEm.UTC()
	if quando.After(agora.Add(5 * time.Minute)) {
		quando = agora.UTC() // relógio do aparelho adiantado: vale a hora do servidor
	}
	if quando.Before(agora.AddDate(0, 0, -30)) {
		return VisitaRegistro{}, apperr.Invalid(map[string]string{"checkin_em": "O check-in é de mais de 30 dias atrás. Registre a visita de novo, com a data de hoje."})
	}
	dia := br.DataEm(quando)
	a, err := lerAncora(ctx, tx, in.ClienteID, cfg.RaioPadraoM)
	if err != nil {
		return VisitaRegistro{}, err
	}
	status, motivo, dist, raio, _ := avaliar(in, a, cfg)

	// a rota e a parada: a informada ou a rota do dia deste vendedor que tem o cliente
	var rota, parada *uuid.UUID
	if in.RotaID != nil {
		// rota de outro vendedor: recusa. Cancelada, refeita ou sem a parada (mudou depois do download): cai na rota do dia, ou fica sem rota.
		var dono uuid.UUID
		err := tx.QueryRow(ctx, `SELECT vendedor_id FROM rotas_visita WHERE id = $1`, *in.RotaID).Scan(&dono)
		if err == nil && dono != vend {
			return VisitaRegistro{}, apperr.Invalid(map[string]string{"rota_id": "Esta rota não é sua."})
		}
		if err != nil && err != pgx.ErrNoRows {
			return VisitaRegistro{}, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT r.id, p.id FROM rotas_visita r JOIN rotas_visita_paradas p ON p.rota_id = r.id
		WHERE r.loja_id = $1 AND r.vendedor_id = $2 AND r.data = $3 AND r.cancelada_em IS NULL AND p.pessoa_id = $4`, loja, vend, dia, in.ClienteID).Scan(&rota, &parada)
	if err != nil && err != pgx.ErrNoRows {
		return VisitaRegistro{}, err
	}
	var fotoKey *string
	if len(foto) > 0 {
		if s.st == nil {
			return VisitaRegistro{}, apperr.InvalidMsg("O envio de fotos não está ligado neste servidor.")
		}
		k := "visitas/" + p.TenantID.String() + "/" + in.ID.String() + ".jpg"
		if err := s.st.Put(ctx, k, foto); err != nil {
			return VisitaRegistro{}, err
		}
		fotoKey = &k
	}
	lista, _ := json.Marshal(in.Checklist)
	if in.Checklist == nil {
		lista = []byte("[]")
	}
	var lat, lng any
	guardado := (in.Lat != nil && in.Lng != nil) || len(foto) > 0 // «ponto_guardado»: há dado a apagar em 12 meses (o ponto ou a foto)
	if in.Lat != nil && in.Lng != nil {
		lat, lng = *in.Lat, *in.Lng
	}
	var prox any
	if in.ProximaVisita != nil {
		prox = *in.ProximaVisita
	}
	if _, err := tx.Exec(ctx, `INSERT INTO visitas (id, tenant_id, loja_id, vendedor_id, user_id, pessoa_id, rota_id, parada_id, dia, checkin_em, lat, lng, precisao_m, ponto_guardado,
			distancia_m, raio_m, status, motivo, justificativa, checklist, resultado, motivo_sem_pedido, proxima_visita, foto_key, ancora_pedida, nota)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)`,
		in.ID, loja, vend, num.UUIDOuNil(p.AtorID()), in.ClienteID, rota, parada, dia, quando, lat, lng, in.PrecisaoM, guardado,
		dist, raio, status, motivo, strings.TrimSpace(in.Justificativa), lista, in.Resultado, strings.TrimSpace(in.MotivoSemPedido), prox, fotoKey, in.DefinirAncora, strings.TrimSpace(in.Nota)); err != nil {
		return VisitaRegistro{}, err
	}
	if in.CheckoutEm != nil {
		if err := concluirVisita(ctx, tx, cfg, in.ID, quando, *in.CheckoutEm, in.PedidoID); err != nil {
			return VisitaRegistro{}, err
		}
	} else if in.AguardaPedido && in.Resultado == "em_andamento" {
		// VU-30: a venda só conta quando o pedido existir; se ele já subiu antes deste check-in, a visita já nasce «pedido»
		if _, err := tx.Exec(ctx, `UPDATE visitas SET aguarda_pedido = true WHERE id = $1`, in.ID); err != nil {
			return VisitaRegistro{}, err
		}
		if err := vendas.MarcarVisitaComPedido(ctx, tx, nil, &in.ID); err != nil {
			return VisitaRegistro{}, err
		}
	}
	// «estou na porta» só vira ponto do cliente se o gestor aceitar a visita (JulgarVisita): até lá o ponto de referência
	// dos outros check-ins não muda, e o ponto do vendedor fica só na visita, sob a retenção de 12 meses.
	if err := audit.Log(ctx, tx, "visita", in.ID, "criar", map[string]any{"cliente_id": in.ClienteID, "status": status, "motivo": motivo, "resultado": in.Resultado}); err != nil {
		return VisitaRegistro{}, err
	}
	return scanVisita(tx.QueryRow(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE v.id = $1`, in.ID))
}

// ---------- Visitas contestadas (gestor) ----------

func (s *Service) ListarVisitas(ctx context.Context, fl FiltroContestadas) ([]VisitaRegistro, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return nil, err
	}
	ate := br.Hoje()
	if fl.Ate != "" {
		ate = fl.Ate
	}
	de := time.Now().AddDate(0, 0, -30).In(br.Fuso).Format("2006-01-02")
	if fl.De != "" {
		de = fl.De
	}
	vend, err := periodoEVendedor(de, ate, fl.VendedorID)
	if err != nil {
		return nil, err
	}
	var out []VisitaRegistro
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cond := `v.loja_id = $1 AND v.dia BETWEEN $2 AND $3 AND v.status = 'contestada' AND ($4::uuid IS NULL OR v.vendedor_id = $4)`
		switch fl.Situacao {
		case "decididas":
			cond += ` AND v.revisao IS NOT NULL`
		case "todas":
		default:
			cond += ` AND v.revisao IS NULL`
		}
		out, err = visitasWhere(ctx, tx, cond, []any{loja, de, ate, vend}, "v.checkin_em DESC")
		return err
	})
	if out == nil {
		out = []VisitaRegistro{}
	}
	return out, err
}

// JulgarVisita registra a decisão do gestor sobre uma visita contestada. «Aceitar» faz a visita valer (e, se a visita criou ou
// moveu o ponto do cliente, o ponto passa a valer como o marcado pelo gestor); «manter» deixa contestada, mas vista.
func (s *Service) JulgarVisita(ctx context.Context, id uuid.UUID, in JulgarInput) (VisitaRegistro, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return VisitaRegistro{}, err
	}
	var out VisitaRegistro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, cliente uuid.UUID
		var status, motivo string
		err := tx.QueryRow(ctx, `SELECT loja_id, pessoa_id, status, motivo FROM visitas WHERE id = $1 FOR UPDATE`, id).Scan(&loja, &cliente, &status, &motivo)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Visita")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if status != "contestada" {
			return apperr.Conflict("Só visitas contestadas passam por decisão.")
		}
		rev := map[string]string{"aceitar": "aceita", "manter": "mantida"}[in.Decisao]
		if rev == "" {
			return apperr.Invalid(map[string]string{"decisao": "Escolha aceitar ou manter."})
		}
		if _, err := tx.Exec(ctx, `UPDATE visitas SET revisao = $2, revisao_obs = $3, revisada_por = $4, revisada_em = now() WHERE id = $1`, id, rev, strings.TrimSpace(in.Observacao), num.UUIDOuNil(authctx.Atual(ctx).AtorID())); err != nil {
			return err
		}
		if rev == "aceita" && (motivo == "ancora_nova" || motivo == "ancora_corrigida") {
			var lat, lng *float64
			if err := tx.QueryRow(ctx, `SELECT lat::float8, lng::float8 FROM visitas WHERE id = $1`, id).Scan(&lat, &lng); err != nil {
				return err
			}
			if lat != nil && lng != nil { // o ponto já apagado pela retenção não vira âncora
				var raio *int
				if err := tx.QueryRow(ctx, `SELECT raio_m FROM cliente_ancoras WHERE pessoa_id = $1`, cliente).Scan(&raio); err != nil && err != pgx.ErrNoRows {
					return err
				}
				_, hash, _ := enderecoDe(ctx, tx, cliente)
				if err := gravarAncora(ctx, tx, cliente, Ponto{*lat, *lng}, "manual", raio, hash); err != nil {
					return err
				}
			}
		}
		if err := audit.Log(ctx, tx, "visita", id, "julgar", map[string]any{"decisao": in.Decisao}); err != nil {
			return err
		}
		out, err = scanVisita(tx.QueryRow(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE v.id = $1`, id))
		return err
	})
	return out, err
}

// FotoDaVisita devolve a foto da fachada de uma visita (só quem vê as rotas, ou o próprio vendedor).
func (s *Service) FotoDaVisita(ctx context.Context, id uuid.UUID) ([]byte, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar+"|"+PermVisitar); err != nil {
		return nil, err
	}
	var key *string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, vend uuid.UUID
		err := tx.QueryRow(ctx, `SELECT foto_key, loja_id, vendedor_id FROM visitas WHERE id = $1`, id).Scan(&key, &loja, &vend)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Foto")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if !perms.Has(ctx, PermVer) && !perms.Has(ctx, PermEditar) {
			meu, _, err := vendedorDoPrincipal(ctx, tx)
			if err != nil {
				return err
			}
			if meu != vend {
				return apperr.SemPermissao()
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if key == nil || s.st == nil {
		return nil, apperr.NotFound("Foto")
	}
	b, err := s.st.Get(ctx, *key)
	if err != nil {
		return nil, apperr.NotFound("Foto")
	}
	return b, nil
}
