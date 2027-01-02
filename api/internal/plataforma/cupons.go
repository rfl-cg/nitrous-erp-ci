package plataforma

// SAAS-05: cupons do Nitrous no console do dono. As regras do cupom ficam em internal/cupons; aqui ficam o dono, o motivo, o código do
// autenticador (liberação sem pagamento) e a auditoria. Nada é cobrado nem enviado.

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cupons"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
)

const msgCodigoAutenticador = "Informe o código do aplicativo autenticador para liberar sem pagamento."

// AcaoCupomEntrada é o motivo de uma ação sobre um cupom.
type AcaoCupomEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
	Versao int    `json:"versao" doc:"Versão do cupom que foi lida"`
}

type ProrrogarCupomEntrada struct {
	ValidoAte string `json:"valido_ate" maxLength:"10" doc:"AAAA-MM-DD"`
	Motivo    string `json:"motivo" maxLength:"300"`
	Versao    int    `json:"versao"`
}

type AplicarCupomEntrada struct {
	EmpresaID          uuid.UUID `json:"empresa_id"`
	Motivo             string    `json:"motivo" maxLength:"300"`
	CodigoAutenticador string    `json:"codigo_autenticador,omitempty" maxLength:"12"`
}

type RetirarBeneficioEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
}

// BeneficioRetirado diz o que a retirada fez.
type BeneficioRetirado struct {
	Uso        cupons.CupomNitrousUso `json:"uso"`
	Restaurado bool                   `json:"situacao_restaurada" doc:"Falso: a empresa foi alterada depois do cupom e continua como está"`
}

// ListarCupons é a lista com filtros.
func (s *Service) ListarCupons(ctx context.Context, f cupons.FiltroCupons) (out httpapi.Page[cupons.CupomNitrous], err error) {
	out.Items = []cupons.CupomNitrous{}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	f.SemCodigo = d.Papel != PapelDono // o código e o link são o próprio benefício: só o dono
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		itens, total, j, err := cupons.Listar(ctx, tx, f, s.Now(), s.appURL)
		if f.SemCodigo {
			for i := range itens {
				itens[i].Codigo, itens[i].Link = "", ""
			}
		}
		if err == nil {
			out = httpapi.Page[cupons.CupomNitrous]{Items: itens, Total: total, Page: j.Page, PerPage: j.Per}
		}
		return err
	})
	return out, err
}

// ResumoCupons são os números do alto da tela.
func (s *Service) ResumoCupons(ctx context.Context) (r cupons.ResumoCuponsNitrous, err error) {
	if _, err := s.Dono(ctx); err != nil {
		return r, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { r, e = cupons.Resumo(ctx, tx, s.Now()); return e })
	return r, err
}

// UsosCupom lista quem usou um cupom.
func (s *Service) UsosCupom(ctx context.Context, id uuid.UUID, pagina, porPagina int) (out httpapi.Page[cupons.CupomNitrousUso], err error) {
	out.Items = []cupons.CupomNitrousUso{}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
			return err
		}
		itens, total, j, err := cupons.Usos(ctx, tx, id, pagina, porPagina)
		if err == nil {
			if d.Papel != PapelDono { // o motivo é texto do dono, como o da auditoria
				for i := range itens {
					itens[i].RetiradoMotivo = ""
				}
			}
			out = httpapi.Page[cupons.CupomNitrousUso]{Items: itens, Total: total, Page: j.Page, PerPage: j.Per}
		}
		return err
	})
	return out, err
}

// provarCodigo exige o código do autenticador (uso único); vazio é o erro do campo com a mensagem de quem chama.
func (s *Service) provarCodigo(ctx context.Context, codigo, msgVazio string) error {
	if codigo == "" {
		return apperr.Invalid(map[string]string{"codigo_autenticador": msgVazio})
	}
	if s.identidade == nil {
		return errors.New("console: conferência do autenticador não ligada")
	}
	err := s.identidade.ProvarCodigoApp(ctx, codigo)
	// código recusado é erro do campo na tela; o limite de tentativas e a falta das duas etapas seguem como vêm
	var e *apperr.Error
	if errors.As(err, &e) && e.Kind == apperr.KindInvalid {
		msg := e.Msg
		for _, m := range e.Fields {
			msg = m
		}
		return apperr.Invalid(map[string]string{"codigo_autenticador": msg})
	}
	return err
}

// provarLiberacao exige o código do autenticador para liberar uma empresa sem pagamento.
func (s *Service) provarLiberacao(ctx context.Context, codigo string) error {
	return s.provarCodigo(ctx, codigo, msgCodigoAutenticador)
}

// CriarCupom cria um cupom; em branco, o código é sorteado.
func (s *Service) CriarCupom(ctx context.Context, in cupons.CupomNitrousEntrada) (out cupons.CupomNitrous, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	cupons.Preparar(f, &in, nil, s.Now())
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return cupons.Conferencias(ctx, tx, f, in) }); err != nil {
		return out, err
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	if in.Tipo == iam.CupomLiberacao {
		if err := s.provarLiberacao(ctx, in.CodigoAutenticador); err != nil {
			return out, err
		}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		codigo := in.Codigo
		// o sorteado que por acaso repete é sorteado de novo; o escolhido repetido é erro do campo
		for tentativa := 0; ; tentativa++ {
			if in.Codigo == "" {
				codigo = cupons.GerarCodigo(in.Tipo)
			}
			if id, err = cupons.Inserir(ctx, tx, codigo, in, s.Now()); err == nil {
				break
			} else if in.Codigo != "" || tentativa >= 4 {
				return err
			}
		}
		if out, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cupom.criar", AlvoTipo: "cupom", AlvoNome: out.Codigo, Motivo: motivo, Dados: map[string]any{"depois": out}})
	})
	return out, err
}

// EditarCupom grava a edição. Depois do primeiro uso o benefício não muda.
func (s *Service) EditarCupom(ctx context.Context, id uuid.UUID, in cupons.CupomNitrousEntrada) (out cupons.CupomNitrous, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	var antes cupons.CupomNitrous
	var provar bool
	conferir := func(tx pgx.Tx, travar bool) error {
		if antes, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, travar); err != nil {
			return err
		}
		if antes.Versao != in.Versao {
			return cupons.ErroVersao()
		}
		return nil
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := conferir(tx, false); err != nil {
			return err
		}
		cupons.Preparar(f, &in, &antes, s.Now())
		mudou := cupons.BeneficioMudou(antes, in)
		if antes.Usos > 0 && mudou {
			f.Add("tipo", "O benefício não pode ser alterado depois do primeiro uso.")
		}
		if in.MaxUsos > 0 && in.MaxUsos < antes.Usos {
			f.Add("max_usos", "O limite não pode ficar abaixo dos usos já feitos.")
		}
		provar = in.Tipo == iam.CupomLiberacao && mudou
		return cupons.Conferencias(ctx, tx, f, in)
	}); err != nil {
		return out, err
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	if provar {
		if err := s.provarLiberacao(ctx, in.CodigoAutenticador); err != nil {
			return out, err
		}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// de novo, com a trava do resgate: um uso pode ter entrado no meio
		if err := conferir(tx, true); err != nil {
			return err
		}
		if antes.Usos > 0 && cupons.BeneficioMudou(antes, in) {
			return apperr.Invalid(map[string]string{"tipo": "O benefício não pode ser alterado depois do primeiro uso."})
		}
		if err := cupons.Atualizar(ctx, tx, id, in.Versao, in, s.Now()); err != nil {
			return err
		}
		if out, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cupom.editar", AlvoTipo: "cupom", AlvoNome: out.Codigo, Motivo: motivo, Dados: map[string]any{"antes": antes, "depois": out}})
	})
	return out, err
}

// mudarCupom é o molde das ações curtas: trava o cupom, confere a versão, grava e audita.
func (s *Service) mudarCupom(ctx context.Context, id uuid.UUID, versao int, motivo, acao string,
	gravar func(tx pgx.Tx, antes cupons.CupomNitrous) error) (out cupons.CupomNitrous, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	if motivo, err = motivoObrigatorio(motivo); err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := cupons.Ler(ctx, tx, id, s.Now(), s.appURL, true)
		if err != nil {
			return err
		}
		if antes.Versao != versao {
			return cupons.ErroVersao()
		}
		if err := gravar(tx, antes); err != nil {
			return err
		}
		out = antes
		if acao != "cupom.excluir" {
			if out, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
				return err
			}
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "cupom", AlvoNome: antes.Codigo, Motivo: motivo, Dados: map[string]any{"antes": antes, "depois": out}})
	})
	return out, err
}

// estadosPermitidos: de que estado cada ação parte e onde chega. «Encerrado» é o fim.
var estadosPermitidos = map[string]struct {
	de   []string
	para string
}{
	"pausar":   {[]string{"ativo"}, "pausado"},
	"reativar": {[]string{"pausado"}, "ativo"},
	"encerrar": {[]string{"ativo", "pausado"}, "encerrado"},
}

// MudarEstadoCupom pausa, reativa ou encerra. Nenhum benefício já concedido é retirado.
func (s *Service) MudarEstadoCupom(ctx context.Context, id uuid.UUID, acao string, in AcaoCupomEntrada) (cupons.CupomNitrous, error) {
	t := estadosPermitidos[acao]
	return s.mudarCupom(ctx, id, in.Versao, in.Motivo, "cupom."+acao, func(tx pgx.Tx, antes cupons.CupomNitrous) error {
		tag, err := tx.Exec(ctx, `UPDATE plataforma_cupons SET estado = $2, versao = versao + 1, atualizado_em = $4 WHERE id = $1 AND estado = ANY($3)`, id, t.para, t.de, s.Now())
		if err == nil && tag.RowsAffected() == 0 {
			err = apperr.Conflict("O cupom está " + antes.Estado + " e não aceita esta ação.")
		}
		return err
	})
}

// ProrrogarCupom aumenta a validade final.
func (s *Service) ProrrogarCupom(ctx context.Context, id uuid.UUID, in ProrrogarCupomEntrada) (cupons.CupomNitrous, error) {
	return s.mudarCupom(ctx, id, in.Versao, in.Motivo, "cupom.prorrogar", func(tx pgx.Tx, antes cupons.CupomNitrous) error {
		f := apperr.Fields{}
		d, ok := br.ParseData(f, "valido_ate", in.ValidoAte)
		switch {
		case antes.Estado == "encerrado":
			return apperr.Conflict("O cupom está encerrado e não aceita esta ação.")
		case antes.ValidoAte == "":
			f.Add("valido_ate", "Este cupom não tem validade final.")
		case ok && (d.Format(br.LayoutData) <= antes.ValidoAte || d.Format(br.LayoutData) < br.DataEm(s.Now())):
			f.Add("valido_ate", "Informe uma data posterior à validade atual, de hoje em diante.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE plataforma_cupons SET valido_ate = $2, versao = versao + 1, atualizado_em = $3 WHERE id = $1`, id, d, s.Now())
		return err
	})
}

// ExcluirCupom apaga um cupom que nunca foi usado.
func (s *Service) ExcluirCupom(ctx context.Context, id uuid.UUID, in AcaoCupomEntrada) error {
	_, err := s.mudarCupom(ctx, id, in.Versao, in.Motivo, "cupom.excluir", func(tx pgx.Tx, antes cupons.CupomNitrous) error {
		if antes.Usos > 0 {
			return apperr.Conflict("O cupom já foi usado e não pode ser excluído. Use «Encerrar».")
		}
		_, err := tx.Exec(ctx, `DELETE FROM plataforma_cupons WHERE id = $1`, id)
		return err
	})
	return err
}

var errSoConferindo = errors.New("cupom: só conferindo")

// AplicarCupom concede o cupom a uma empresa que já existe.
func (s *Service) AplicarCupom(ctx context.Context, id uuid.UUID, in AplicarCupomEntrada) (out cupons.CupomNitrous, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return out, err
	}
	var nome string
	// confere tudo numa transação que é desfeita, para um cupom que não vale não gastar o código do autenticador
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if out, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, in.EmpresaID).Scan(&nome); errors.Is(err, pgx.ErrNoRows) {
			return apperr.Invalid(map[string]string{"empresa_id": "Selecione uma empresa cadastrada."})
		} else if err != nil {
			return err
		}
		if err := cupons.Aplicar(ctx, tx, in.EmpresaID, out.Codigo, s.Now()); err != nil {
			return err
		}
		return errSoConferindo
	})
	if !errors.Is(err, errSoConferindo) {
		return out, err
	}
	if out.Tipo == iam.CupomLiberacao {
		if err := s.provarLiberacao(ctx, in.CodigoAutenticador); err != nil {
			return out, err
		}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := cupons.Aplicar(ctx, tx, in.EmpresaID, out.Codigo, s.Now()); err != nil {
			return err
		}
		if out, err = cupons.Ler(ctx, tx, id, s.Now(), s.appURL, false); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cupom.aplicar", AlvoTipo: "empresa", EmpresaID: in.EmpresaID, AlvoNome: nome, Motivo: motivo,
			Dados: map[string]any{"cupom": out.Codigo, "beneficio": out.Descricao}})
	})
	if err == nil {
		s.empresaMudou()
	}
	return out, err
}

// empresaMudou: o teste, o plano ou o serviço da empresa mudaram; os caches de somente consulta e de liberação são refeitos.
func (s *Service) empresaMudou() {
	s.invalidarBloqueadas()
	s.planoMudou()
}

// RetirarBeneficio desfaz o benefício de um uso (encerrar ou pausar o cupom nunca retira nada).
func (s *Service) RetirarBeneficio(ctx context.Context, uso uuid.UUID, in RetirarBeneficioEntrada) (out BeneficioRetirado, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		r, err := cupons.Retirar(ctx, tx, uso, s.Now(), d.UserID, motivo)
		if err != nil {
			return err
		}
		out.Restaurado = r.Restaurado
		if out.Uso, err = cupons.LerUso(ctx, tx, uso); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cupom.retirar_beneficio", AlvoTipo: "empresa", EmpresaID: r.EmpresaID, AlvoNome: out.Uso.Empresa, Motivo: motivo,
			Dados: map[string]any{"beneficio": out.Uso.Descricao, "situacao_restaurada": r.Restaurado}})
	})
	if err == nil {
		s.empresaMudou()
	}
	return out, err
}
