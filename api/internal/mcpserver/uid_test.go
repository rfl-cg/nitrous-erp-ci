package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/portal"
	"nitrous/api/internal/prospeccao"
	"nitrous/api/internal/rotas"
)

// uid, uidOpcional e uidPonteiro: o mesmo id dá o mesmo resultado nas três, e só o vazio muda entre elas (DUP-97).
func TestUIDOpcionalPonteiro(t *testing.T) {
	valido := "0b9f3c4e-6a1d-4f2b-9c3e-7d8a5b6c4e2f"
	casos := []struct {
		nome, s      string
		id           uuid.UUID
		erro         bool // uid, uidOpcional e uidPonteiro recusam
		vazioPermite bool // uidOpcional e uidPonteiro aceitam (vazio)
	}{
		{"válido", valido, uuid.MustParse(valido), false, false},
		{"vazio", "", uuid.Nil, true, true},
		{"malformado", "nao-e-uuid", uuid.Nil, true, false},
		// uuid.Parse lê 38 caracteres como a forma {uuid} sem conferir as chaves: um espaço de cada lado passa.
		// É o comportamento de uid desde sempre; não muda aqui (regra 11).
		{"com um espaço de cada lado", " " + valido + " ", uuid.MustParse(valido), false, false},
		{"com espaço só no fim", valido + " ", uuid.Nil, true, false},
		{"com espaço no meio", valido[:8] + " " + valido[9:], uuid.Nil, true, false},
		{"só espaços", "   ", uuid.Nil, true, false},
	}
	inválido := func(t *testing.T, err error) {
		t.Helper()
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != apperr.KindInvalid || ae.Msg != "loja_id inválido" {
			t.Fatalf("erro = %v, quer apperr inválido «loja_id inválido»", err)
		}
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			id, err := uid(c.s, "loja_id")
			if c.erro {
				inválido(t, err)
			} else if err != nil || id != c.id {
				t.Fatalf("uid = %v, %v; quer %v", id, err, c.id)
			}

			op, err := uidOpcional(c.s, "loja_id")
			switch {
			case c.vazioPermite:
				if err != nil || op != uuid.Nil {
					t.Fatalf("uidOpcional(vazio) = %v, %v; quer uuid.Nil", op, err)
				}
			case c.erro:
				inválido(t, err)
				if op != uuid.Nil {
					t.Fatalf("uidOpcional com erro devolveu %v", op)
				}
			default:
				if err != nil || op != c.id {
					t.Fatalf("uidOpcional = %v, %v; quer %v", op, err, c.id)
				}
			}

			p, err := uidPonteiro(c.s, "loja_id")
			switch {
			case c.vazioPermite:
				if err != nil || p != nil {
					t.Fatalf("uidPonteiro(vazio) = %v, %v; quer nil", p, err)
				}
			case c.erro:
				inválido(t, err)
				if p != nil {
					t.Fatalf("uidPonteiro com erro devolveu %v", *p)
				}
			default:
				if err != nil || p == nil || *p != c.id {
					t.Fatalf("uidPonteiro = %v, %v; quer &%v", p, err, c.id)
				}
			}
		})
	}
}

// DUP-203: o texto do erro de uid é «<campo> inválido» para qualquer campo: é o texto que as ferramentas devolviam quando cada uma
// escrevia o uuid.Parse à mão (regra 11: a resposta não muda).
func TestUIDTextoPorCampo(t *testing.T) {
	campos := []string{"id", "conta_id", "lancamento_id", "compra_id", "produto_id", "cliente_id", "fornecedor_id", "anuncio_id",
		"pergunta_id", "recebimento_id", "condicao_id", "lote_id", "loja_id", "webhook_id", "alvo_id"}
	for _, campo := range campos {
		_, err := uid("nao-e-uuid", campo)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != apperr.KindInvalid || ae.Msg != campo+" inválido" {
			t.Errorf("uid(%q) = %v, quer apperr inválido «%s inválido»", campo, err, campo)
		}
	}
}

// DUP-203: uma ferramenta de cada arquivo que passou a usar uid recusa o id malformado com «<campo> inválido», sem chegar ao service
// (os services de depsVazias estão zerados: chegar a um quebraria o teste). Fica de fora o que não dá para chamar sem banco: os
// outros pontos de cada arquivo seguem o mesmo molde e são cobertos pelo teste do app (MCP, canais, estoque, boletos, cheques…).
func TestFerramentasRecusamIDMalformado(t *testing.T) {
	d := depsVazias()
	// Os services que registram as ferramentas de canais, Mercado Pago, portal, rotas e prospecção (fora de depsVazias, que a lista de escritas usa).
	d.Canais, d.Integracoes, d.Portal, d.Rotas, d.Prospeccao = &canais.Service{}, &integracoes.Service{}, &portal.Service{}, &rotas.Service{}, &prospeccao.Service{}
	_, defs := Build(d)
	porNome := map[string]func(context.Context, []byte) (any, error){}
	for _, d := range defs {
		run := d.Run
		porNome[d.Tool.Name] = func(ctx context.Context, args []byte) (any, error) { return run(ctx, args) }
	}
	casos := []struct{ arquivo, ferramenta, campo string }{
		{"canais.go", "atividade_canais", "conta_id"},
		{"estoque.go", "ver_custo_produto", "produto_id"},
		{"canais_perguntas.go", "ver_pergunta_canal", "pergunta_id"},
		{"boletos.go", "consultar_boleto", "id"},
		{"mercadopago.go", "status_link_pagamento", "id"},
		{"cheques.go", "devolver_cheque", "id"},
		{"agenda.go", "concluir_item_agenda", "id"},
		{"cobranca.go", "ver_cobranca_conta", "lancamento_id"},
		{"condicoes.go", "simular_condicao_pagamento", "condicao_id"},
		{"espera.go", "anotar_lista_espera", "cliente_id"},
		{"financeiro.go", "baixar_lancamento", "id"},
		{"portal.go", "listar_portal_cliente", "id"},
		{"rotas.go", "ver_rota_visita", "id"},
		{"adiantamentos.go", "consultar_adiantamentos_fornecedor", "fornecedor_id"},
		{"aprovacoes.go", "solicitar_aprovacao", "alvo_id"},
		{"canais_etiquetas.go", "marcar_etiquetas_impressas_canais", "lote_id"},
		{"escritas.go", "consultar_pedido_aprovacao", "id"},
		{"eventos.go", "listar_eventos", "agregado_id"},
		{"prospeccao.go", "ver_prospeccao", "id"},
		{"webhooks.go", "listar_entregas_webhook", "webhook_id"},
	}
	for _, c := range casos {
		t.Run(c.arquivo, func(t *testing.T) {
			run := porNome[c.ferramenta]
			if run == nil {
				t.Fatalf("ferramenta %s não existe", c.ferramenta)
			}
			_, err := run(context.Background(), []byte(`{"`+c.campo+`":"nao-e-uuid"}`))
			if err == nil || err.Error() != c.campo+" inválido" {
				t.Fatalf("%s com %s malformado: erro = %v, quer «%s inválido»", c.ferramenta, c.campo, err, c.campo)
			}
		})
	}
}

// MCP-66, ROB-144 e MCP-70: toda ferramenta «atualizar_*» com «id» e toda «salvar_*» com «id», «embalagem_id» ou «vinculo_id» recusa o
// id zerado antes de chegar ao service (nos services ele cadastra um registro novo) e antes de virar pedido de aprovação. Percorre o
// catálogo inteiro, para a próxima ferramenta já nascer coberta: chegar a um service zerado quebra o teste.
func TestAtualizarRecusaIDZerado(t *testing.T) {
	d := depsComTudo()
	_, defs := Build(d)
	b := construir(d)
	feitas := map[string]int{}
	for _, d := range defs {
		prefixo, _, _ := strings.Cut(d.Tool.Name, "_")
		if prefixo != "atualizar" && prefixo != "salvar" {
			continue
		}
		var esquema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(d.Tool.Schema, &esquema); err != nil {
			t.Fatalf("%s: esquema: %v", d.Tool.Name, err)
		}
		campos := []string{"id"}
		if prefixo == "salvar" {
			campos = append(campos, "embalagem_id", "vinculo_id")
		}
		for _, campo := range campos {
			if _, ok := esquema.Properties[campo]; !ok {
				continue
			}
			feitas[prefixo]++
			t.Run(d.Tool.Name, func(t *testing.T) {
				// os outros ids obrigatórios vão preenchidos, para a recusa ser a do id do registro
				args := map[string]string{}
				for _, r := range esquema.Required {
					if strings.HasSuffix(r, "_id") {
						args[r] = uuid.NewString()
					}
				}
				args[campo] = uuid.Nil.String()
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				confere := func(onde string, err error) {
					var ae *apperr.Error
					if !errors.As(err, &ae) || ae.Kind != apperr.KindInvalid || ae.Msg != campo+" inválido" {
						t.Errorf("%s: erro = %v, quer apperr inválido «%s inválido»", onde, err, campo)
					}
				}
				_, err = d.Run(context.Background(), raw)
				confere("ferramenta", err)
				validar := b.escritas[d.Tool.Name].validar
				if validar == nil {
					t.Fatal("sem validação de pedido")
				}
				confere("pedido de aprovação", validar(raw))
				// o que a validação recusa segue para a ferramenta sem aprovação: ela tem de recusar o id malformado também
				args[campo] = "x"
				if raw, err = json.Marshal(args); err != nil {
					t.Fatal(err)
				}
				if _, err = d.Run(context.Background(), raw); err == nil {
					t.Errorf("ferramenta aceitou «%s» malformado", campo)
				}
			})
		}
	}
	if feitas["atualizar"] < 19 || feitas["salvar"] < 35 {
		t.Fatalf("percorri %v ferramentas com id, esperava ao menos 19 atualizar_* e 35 salvar_*", feitas)
	}
	t.Logf("percorridas: %v", feitas)
}

// MCP-70: sem o id ou com ele vazio a salvar_* continua cadastrando; só o id dado e zerado é recusado.
func TestIDOpcionalDeRegistro(t *testing.T) {
	novo := uuid.New()
	var nenhum *uuid.UUID
	for nome, ler := range map[string]func() (uuid.UUID, error){
		"texto vazio":   func() (uuid.UUID, error) { return uidDeRegistroOpcional("", "id") },
		"ponteiro nulo": func() (uuid.UUID, error) { return uidDeRegistroOpcional(nenhum, "id") },
	} {
		if id, err := ler(); err != nil || id != uuid.Nil {
			t.Errorf("%s: %v, %v; quer uuid.Nil sem erro", nome, id, err)
		}
	}
	if id, err := uidDeRegistroOpcional(&novo, "id"); err != nil || id != novo {
		t.Errorf("ponteiro: %v, %v; quer %v", id, err, novo)
	}
	if id, err := uidDeRegistroOpcional(novo.String(), "id"); err != nil || id != novo {
		t.Errorf("texto: %v, %v; quer %v", id, err, novo)
	}
}

// ROB-144: o id zerado não passa na validação do pedido (não nasce pedido de aprovação, e o que já esperava falha ao ser aprovado).
func TestAtualizarComIDZeradoNaoViraPedido(t *testing.T) {
	b := construir(depsComTudo())
	for nome, args := range map[string]string{
		"atualizar_atividade_servico": `{"id":"%s","nome":"x","codigo_tributacao":"010101"}`,
		"atualizar_intermediador":     `{"id":"%s","nome":"x","cnpj":"11222333000181","id_cad_int_tran":"abc"}`,
		"atualizar_regra_ncm":         `{"id":"%s","ncm":"22021000","regras":[{"grupo_tributacao":"x"}]}`,
		"atualizar_meta_venda":        `{"id":"%s","mes":"2026-12","loja_id":"0190a000-0000-7000-8000-000000000001","valor":"10,00"}`,
	} {
		validar := b.escritas[nome].validar
		if validar == nil {
			t.Fatalf("%s: sem validação de pedido", nome)
		}
		if err := validar(json.RawMessage(fmt.Sprintf(args, uuid.NewString()))); err != nil {
			t.Errorf("%s: id de verdade recusado: %v", nome, err)
		}
		var ae *apperr.Error
		if err := validar(json.RawMessage(fmt.Sprintf(args, uuid.Nil))); !errors.As(err, &ae) || ae.Msg != "id inválido" {
			t.Errorf("%s: id zerado = %v, quer «id inválido»", nome, err)
		}
	}
}
