package registros

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
)

// Todo campo que o histórico de produto, serviço e cadastro pode citar tem nome em português.
func TestCamposDoHistoricoTemNome(t *testing.T) {
	semNome := map[string]bool{"id": true, "atualizado_em": true, "fotos": true, "campos_ocultos": true, "campos_revelaveis": true, "avisos": true}
	for _, v := range []any{itens.Item{}, cadastros.PessoaInput{}} {
		tipo := reflect.TypeOf(v)
		for i := range tipo.NumField() {
			chave, _, _ := strings.Cut(tipo.Field(i).Tag.Get("json"), ",")
			if chave != "" && chave != "-" && !semNome[chave] && nomesCampo[chave] == "" {
				t.Errorf("%s.%s sem nome em nomesCampo", tipo.Name(), chave)
			}
		}
	}
}

// Os nomes são os do histórico das fichas: a mesma alteração não tem dois nomes.
func TestCamposMesmoNomeDaFicha(t *testing.T) {
	raw, err := os.ReadFile("../../../apps/web/src/ui/Mudancas.tsx")
	if err != nil {
		t.Skip("sem o código do app web nesta cópia")
	}
	_, bloco, _ := strings.Cut(string(raw), "const ROTULOS")
	bloco, _, _ = strings.Cut(bloco, "}")
	pares := regexp.MustCompile(`(\w+): "([^"]+)"`).FindAllStringSubmatch(bloco, -1)
	if len(pares) == 0 {
		t.Fatal("não achei os rótulos em Mudancas.tsx")
	}
	for _, p := range pares {
		if nomesCampo[p[1]] != p[2] {
			t.Errorf("%s: a ficha diz %q e a central %q", p[1], p[2], nomesCampo[p[1]])
		}
	}
}

func TestCamposDoEventoNaoMostraChaveNemIdentificador(t *testing.T) {
	campos, semValor, outros := camposDoEvento("funcionario", []byte(`{"mudancas":{
		"regra_formas":{"de":["0190a000-0000-7000-8000-000000000001"],"para":[]},
		"preco_travado":{"de":false,"para":true},
		"chave_nova":{"de":"segredo","para":"outro"}}}`))
	if len(campos) != 1 || campos[0].Campo != "Preço travado" || *campos[0].Antes != "Não" || *campos[0].Depois != "Sim" {
		t.Fatalf("campos: %+v", campos)
	}
	if len(semValor) != 1 || semValor[0] != "Formas de pagamento permitidas" || outros != 1 {
		t.Fatalf("sem valor %v, outros %d", semValor, outros)
	}
	campos, semValor, _ = camposDoEvento("produto", []byte(`{"campos":["nome","precos"],"mudancas":{"preco:abc":{"de":null,"para":"3.4567","rotulo":"Atacado"}}}`))
	if len(campos) != 1 || campos[0].Campo != "Preço (Atacado)" || campos[0].Antes != nil || *campos[0].Depois != "R$ 3,4567" || len(semValor) != 1 || semValor[0] != "Nome" {
		t.Fatalf("produto: %+v %v", campos, semValor)
	}
	// um lançamento guarda em «campos» o pedido inteiro, não um de/para: nada dele é lido
	campos, semValor, outros = camposDoEvento("lancamento", []byte(`{"campos":{"valor":"10.00"}}`))
	if len(campos) != 0 || len(semValor) != 0 || outros != 0 {
		t.Fatalf("lançamento: %+v %v %d", campos, semValor, outros)
	}
}
