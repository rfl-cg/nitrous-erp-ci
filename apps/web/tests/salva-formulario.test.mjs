import assert from "node:assert/strict";
import test from "node:test";
import { salvaOFormulario } from "../src/lib/salva-formulario.ts";

test("TROCA-LOJA-63: só a gravação do formulário zera o «há algo digitado»", () => {
  for (const c of ["/v1/vendas", "/v1/vendas/1/gerar-venda", "/v1/financeiro/contas-a-pagar", "/v1/financeiro/contas-fixas/gerar", "/v1/crm-campo/roteiro/gerar", "/v1/fiscal/nfe/importar-xml", "/v1/contagens/ciclica/config"]) {
    assert.ok(salvaOFormulario(c), c);
  }
  for (const c of ["/v1/vendas/frete/cotar", "/v1/fiscal/homologacao/pre-checagem", "/v1/integracoes/conexoes/1/testar", "/v1/relatorios-personalizados/gerar", "/v1/relatorios-personalizados/exportar", "/v1/clientes/exportar/aprovacao", "/v1/fiscal/nfse/xmls", "/v1/compras/xml", "/v1/rotas-visita/sugerir-ordem", "/v1/fiscal/nfe/calcular", "/v1/ia/transcrever", "/v1/reajustes-preco/previa"]) {
    assert.ok(!salvaOFormulario(c), c);
  }
});
