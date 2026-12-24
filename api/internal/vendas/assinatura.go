package vendas

// Assinatura digital (V-03): o aceite eletrônico do cliente no link público do orçamento e da venda.
// O aceite guarda nome, CPF (opcional), data, IP, navegador e o SHA-256 do conteúdo do documento naquele momento;
// se o documento mudar depois, o hash atual deixa de bater e a tela mostra "documento alterado após a assinatura".

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

const (
	AssinNaoExigida = "nao_exigida"
	AssinPendente   = "pendente"
	AssinAssinado   = "assinado"
	AssinAlterado   = "alterado"
)

// AssinaturaDoc é o estado da assinatura de um documento (na tela, no link, na impressão e no MCP).
type AssinaturaDoc struct {
	Exigida     bool       `json:"exigida" doc:"A situação atual tem a automação de assinatura digital"`
	PodeAssinar bool       `json:"pode_assinar" doc:"Exigida e ainda sem aceite do documento"`
	Estado      string     `json:"estado" enum:"nao_exigida,pendente,assinado,alterado" doc:"alterado = o documento mudou depois do aceite"`
	Nome        string     `json:"nome"`
	CPF         string     `json:"cpf"`
	AssinadoEm  *time.Time `json:"assinado_em"`
	IP          string     `json:"ip"`
	UserAgent   string     `json:"user_agent"`
	Hash        string     `json:"hash" doc:"SHA-256 do conteúdo no momento do aceite"`
	HashAtual   string     `json:"hash_atual" doc:"SHA-256 do conteúdo de agora (o cliente devolve ao assinar)"`
	Versoes     int        `json:"versoes" doc:"Quantidade de aceites do documento"`
	Tipo        string     `json:"tipo" doc:"link = aceite pelo link do cliente; presencial = assinatura na tela do vendedor (VC-07); vazio = sem aceite"`
	TemImagem   bool       `json:"tem_imagem" doc:"A assinatura presencial guarda o traço do cliente (GET .../assinatura-presencial/imagem)"`
	TemFoto     bool       `json:"tem_foto" doc:"A assinatura presencial veio com a foto da fachada (GET .../assinatura-presencial/foto); some depois de 12 meses"`
	Lat         *float64   `json:"lat" doc:"Localização na hora da assinatura presencial (opcional; nunca no link público)"`
	Lng         *float64   `json:"lng"`
	Texto       string     `json:"texto" doc:"Frase pronta para mostrar na tela"`
}

type AssinarInput struct {
	Nome     string `json:"nome" minLength:"1" maxLength:"120" doc:"Nome completo de quem aceita"`
	CPF      string `json:"cpf,omitempty" required:"false" maxLength:"14" doc:"Opcional; com ou sem pontuação"`
	Concordo bool   `json:"concordo" doc:"\"Li e concordo\" marcado"`
	Hash     string `json:"hash" minLength:"64" maxLength:"64" doc:"hash_atual da assinatura, como o cliente viu o documento"`
}

// AssinarReq é a entrada das rotas públicas de aceite; o Resolve guarda o IP de quem chamou.
type AssinarReq struct {
	httpapi.TokenLink
	UserAgent string `header:"User-Agent"`
	Body      AssinarInput
	remoto    string
}

func (r *AssinarReq) Resolve(ctx huma.Context) []error {
	r.remoto = ctx.RemoteAddr()
	return nil
}

func (r *AssinarReq) meta() metaAceite { return MetaAceite(r.remoto, r.UserAgent) }

// metaAceite: de onde veio o aceite.
type metaAceite struct{ ip, agente string }

// MetaAceite é preenchida pela camada HTTP a partir da requisição.
func MetaAceite(remoteAddr, userAgent string) metaAceite {
	ip := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		ip = h
	}
	userAgent = texto.LimitarBytes(userAgent, 400)
	return metaAceite{ip: ip, agente: userAgent}
}

// alvoAssinatura aponta o pedido assinado, em uma etapa.
type alvoAssinatura struct {
	id       uuid.UUID
	etapa    string // orcamento | venda
	situacao uuid.UUID
}

// A linha que o aceite acrescenta à observação do documento (a referência grava "[Assinado pelo cliente em ...]").
// Ela fica fora do hash: assinar não pode "alterar" o que foi assinado.
var reLinhaAssinatura = regexp.MustCompile(`(?m)^\[Assinado pelo cliente .*\]\s*$`)

func semLinhaAssinatura(obs string) string {
	return strings.TrimSpace(reLinhaAssinatura.ReplaceAllString(obs, ""))
}

func hashConteudo(v any) string {
	b, _ := json.Marshal(v)
	return token.HashHexDe(b)
}

type itemHash struct {
	Tipo, Codigo, Nome, Variacao, Detalhes, Quantidade, Unidade, ValorUnit, Desconto, DescontoTipo, Subtotal string
	Opcional                                                                                                 bool `json:",omitempty"` // ORC-03: a linha opcional aceita (omitido nas fechadas: o hash antigo não muda)
}

type parcelaHash struct {
	Numero            int
	Vencimento, Valor string
	Forma, Obs        string
}

func itensHash(itens []PedidoItem) []itemHash {
	out := make([]itemHash, 0, len(itens))
	for _, it := range itens {
		if !it.contaNoTotal() {
			continue // ORC-03: o hash cobre o que o cliente aceitou; opcional recusado fica de fora
		}
		out = append(out, itemHash{it.Tipo, it.Codigo, it.Nome, it.Variacao, it.Detalhes, it.Quantidade, it.Unidade, it.ValorUnit, it.Desconto, it.DescontoTipo, it.Subtotal, it.Opcional})
	}
	return out
}

func parcelasHash(ps []ParcelaPedido) []parcelaHash {
	out := make([]parcelaHash, 0, len(ps))
	for _, p := range ps {
		out = append(out, parcelaHash{p.Numero, p.Vencimento, p.Valor, p.FormaNome, p.Observacao})
	}
	return out
}

// hashPedido: itens, valores, condições e textos que o cliente aceita. Não entram situação, datas de controle
// nem observação interna (podem mudar sem mudar o que foi aceito).
func hashPedido(p Pedido) string {
	return hashConteudo(struct {
		V                                                                     int
		Cliente, Documento                                                    string
		Itens                                                                 []itemHash
		Frete, Desconto, TotalProdutos, TotalServicos, Total, Condicao        string
		Parcelas                                                              []parcelaHash
		Validade, Prazo, AosCuidados, Introducao, Transportadora, Observacoes string
		Endereco                                                              *EnderecoEntrega
	}{1, p.ClienteNome, p.ClienteDocumento, itensHash(p.Itens), p.Frete, p.DescontoValor, p.TotalProdutos, p.TotalServicos, p.Total, p.Condicao,
		parcelasHash(p.Parcelas), p.Validade, p.PrazoEntrega, p.AosCuidados, p.Introducao, p.TransportadoraNome, semLinhaAssinatura(p.Observacoes), p.EnderecoEntrega})
}

func quando(t time.Time) string { return br.DataHoraBREm(t) }

// assinaturaDoc monta o estado da assinatura do documento (hashAtual = conteúdo de agora).
func assinaturaDoc(ctx context.Context, tx pgx.Tx, a alvoAssinatura, hashAtual string) (AssinaturaDoc, error) {
	out := AssinaturaDoc{HashAtual: hashAtual, Estado: AssinNaoExigida}
	if err := tx.QueryRow(ctx, `SELECT assinatura FROM situacoes_pedido WHERE id = $1`, a.situacao).Scan(&out.Exigida); err != nil {
		return out, err
	}
	// O aceite pertence ao documento, inclusive após conversão em venda.
	var feito time.Time
	err := tx.QueryRow(ctx, `SELECT nome, coalesce(cpf,''), created_at, coalesce(ip,''), coalesce(user_agent,''), hash, count(*) OVER (),
			tipo, imagem IS NOT NULL, foto IS NOT NULL, lat::float8, lng::float8
		FROM assinaturas WHERE pedido_id = $1 ORDER BY (substituida_em IS NULL) DESC, created_at DESC, id DESC LIMIT 1`, a.id).
		Scan(&out.Nome, &out.CPF, &feito, &out.IP, &out.UserAgent, &out.Hash, &out.Versoes, &out.Tipo, &out.TemImagem, &out.TemFoto, &out.Lat, &out.Lng)
	switch {
	case err == pgx.ErrNoRows:
		if out.Exigida {
			out.Estado = AssinPendente
			out.Texto = "Aguardando a assinatura do cliente."
		}
	case err != nil:
		return out, err
	default:
		out.AssinadoEm = &feito
		if out.Hash == hashAtual {
			out.Estado = AssinAssinado
			out.Texto = fmt.Sprintf("Assinado por %s em %s.", out.Nome, quando(feito))
		} else {
			out.Estado = AssinAlterado
			out.Texto = fmt.Sprintf("Documento alterado após a assinatura de %s em %s.", out.Nome, quando(feito))
		}
	}
	out.PodeAssinar = out.Exigida && out.AssinadoEm == nil
	return out, nil
}

// paraPublico: o que o cliente vê no link (sem IP, navegador nem hash do aceite; CPF mascarado).
func (a AssinaturaDoc) paraPublico() AssinaturaDoc {
	a.IP, a.UserAgent, a.Hash = "", "", ""
	a.Lat, a.Lng, a.TemImagem, a.TemFoto = nil, nil, false, false
	a.CPF = br.MascararCPF(a.CPF)
	return a
}

func (in AssinarInput) validar() (cpf string, err error) {
	f := apperr.Fields{}
	if p := strings.Fields(in.Nome); len(p) < 2 {
		f.Add("nome", "Informe o nome completo.")
	}
	if d := br.Digits(in.CPF); strings.TrimSpace(in.CPF) != "" {
		if !br.ValidCPF(d) {
			f.Add("cpf", "CPF inválido.")
		}
		cpf = d
	}
	if !in.Concordo {
		f.Add("concordo", "Marque \"Li e concordo\" para assinar.")
	}
	return cpf, f.Err()
}

// registrarAceite grava o aceite do link (V-03) no documento já travado (FOR UPDATE) e devolve o estado novo.
// hashAtual e obs vêm do documento lido na mesma transação.
func registrarAceite(ctx context.Context, tx pgx.Tx, a alvoAssinatura, hashAtual, obs string, in AssinarInput, meta metaAceite) (AssinaturaDoc, error) {
	cpf, err := in.validar()
	if err != nil {
		return AssinaturaDoc{}, err
	}
	est, err := assinaturaDoc(ctx, tx, a, hashAtual)
	if err != nil {
		return est, err
	}
	switch {
	case !est.Exigida:
		return est, apperr.Conflict("Este documento não está aguardando assinatura.")
	case est.AssinadoEm != nil:
		return est, apperr.Conflict("Este documento já foi assinado. Cada documento tem uma única assinatura.")
	case in.Hash != hashAtual:
		return est, apperr.Conflict("O documento foi alterado desde que você o abriu. Recarregue a página e confira antes de assinar.")
	}
	return gravarAceite(ctx, tx, a, hashAtual, obs, dadosAceite{Nome: in.Nome, CPF: cpf, IP: meta.ip, Agente: meta.agente})
}

// dadosAceite é o que muda entre o aceite do link (V-03: CPF, IP e navegador) e o presencial (VC-07: traço, foto, localização e a
// origem do traço). O resto da gravação é uma só.
type dadosAceite struct {
	Nome, CPF, IP, Agente string
	Presencial            *aceitePresencial
}

type aceitePresencial struct {
	Imagem      []byte
	Foto        []byte // foto da fachada (LX-11), opcional
	Lat, Lng    *float64
	HashCliente string
	ColhidaEm   *time.Time
	UsuarioID   any
}

// gravarAceite é a parte comum dos dois aceites, com o documento já travado e as regras conferidas por quem chama: grava a linha
// (a assinatura anterior, se houver, vai para o histórico), acrescenta a linha do aceite à observação, registra na auditoria e
// devolve o estado novo.
func gravarAceite(ctx context.Context, tx pgx.Tx, a alvoAssinatura, hash, obs string, d dadosAceite) (AssinaturaDoc, error) {
	nome := texto.Espacos(d.Nome)
	if _, err := tx.Exec(ctx, `UPDATE assinaturas SET substituida_em = now() WHERE pedido_id = $1 AND substituida_em IS NULL`, a.id); err != nil {
		return AssinaturaDoc{}, err
	}
	tipo := "link"
	var imagem, foto []byte
	var lat, lng *float64
	var hashCliente string
	var colhida *time.Time
	var usuario any
	if p := d.Presencial; p != nil {
		tipo, imagem, foto, lat, lng, hashCliente, colhida, usuario = "presencial", p.Imagem, p.Foto, p.Lat, p.Lng, p.HashCliente, p.ColhidaEm, p.UsuarioID
	}
	var feito time.Time
	err := tx.QueryRow(ctx, `INSERT INTO assinaturas (id, tenant_id, pedido_id, etapa, nome, cpf, hash, ip, user_agent, tipo, imagem, lat, lng, hash_cliente, colhida_em, usuario_id, foto)
		VALUES ($1, app_tenant(), $2, $3, $4, nullif($5,''), $6, nullif($7,''), nullif($8,''), $9, $10, $11, $12, nullif($13,''), $14, $15, $16) RETURNING created_at`,
		uuid.Must(uuid.NewV7()), a.id, a.etapa, nome, d.CPF, hash, d.IP, d.Agente, tipo, imagem, lat, lng, hashCliente, colhida, usuario, foto).Scan(&feito)
	if err != nil {
		return AssinaturaDoc{}, db.UnicaEmConflito(err, "Este documento já foi assinado. Cada documento tem uma única assinatura.")
	}
	// a observação do documento ganha a linha do aceite, como na referência
	linha := fmt.Sprintf("[Assinado pelo cliente %s em %s]", nome, quando(feito))
	novaObs := strings.TrimSpace(obs)
	if novaObs != "" {
		novaObs += "\n"
	}
	if _, err := tx.Exec(ctx, `UPDATE pedidos SET observacoes = $2, updated_at = now() WHERE id = $1`, a.id, novaObs+linha); err != nil {
		return AssinaturaDoc{}, err
	}
	det := map[string]any{"nome": nome, "etapa": a.etapa, "hash": hash, "tipo": tipo}
	if d.Presencial != nil {
		det["com_localizacao"] = d.Presencial.Lat != nil
		if d.Presencial.Foto != nil {
			det["com_foto"] = true
		}
	} else {
		det["ip"], det["texto"] = d.IP, linha
	}
	if d.CPF != "" {
		det["cpf"] = br.MascararCPF(d.CPF)
	}
	if err := audit.Log(ctx, tx, "pedido", a.id, "assinado", det); err != nil {
		return AssinaturaDoc{}, err
	}
	return assinaturaDoc(ctx, tx, a, hash)
}

// comoCliente resolve o token do link e roda fn na empresa dele, com o principal "cliente (link)".
func (s *Service) comoCliente(ctx context.Context, tabela, tok string, fn func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error) error {
	var tenant, id uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_link_documento($1, $2)`, tabela, strings.TrimSpace(tok)).Scan(&tenant, &id)
	})
	if err != nil {
		return linkpublico.Indisponivel()
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Cliente (link)", Tipo: "cliente", Canal: "link"})
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return fn(ctx, tx, id) })
}

// AssinarPedido: o cliente aceita o orçamento ou a venda pelo link (sem login).
func (s *Service) AssinarPedido(ctx context.Context, tok string, in AssinarInput, meta metaAceite) (AssinaturaDoc, error) {
	var out AssinaturaDoc
	err := s.comoCliente(ctx, "pedidos", tok, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := conferirAceitavel(p, "assinado"); err != nil {
			return err
		}
		out, err = registrarAceite(ctx, tx, alvoAssinatura{id, p.Etapa, p.Situacao.ID}, hashPedido(p), p.Observacoes, in, meta)
		return err
	})
	return out.paraPublico(), err
}
