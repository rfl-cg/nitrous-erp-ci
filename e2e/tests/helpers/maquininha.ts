import { expect, type APIRequestContext, type Page } from "@playwright/test";
import { API_BASE as base } from "./ambiente";

/**
 * MP-04: põe a maquininha Point (Mercado Pago falso) para cobrar uma conta a receber, tudo por API. Serve aos specs dos repasses, que
 * conferem o diálogo de confirmação de quem baixa essa conta por outro caminho. Precisa ser antes de a conta entrar na conciliação.
 */
export async function cobrarNaMaquininha(request: APIRequestContext, cabecalho: Record<string, string>, lancamentoId: string) {
  const chamar = async (metodo: "get" | "post" | "put", rota: string, data?: unknown) => {
    const r = await request[metodo](base + "/v1" + rota, { headers: cabecalho, ...(data ? { data } : {}) });
    expect(r.ok(), `${rota}: ${await r.text()}`).toBeTruthy();
    return r.json();
  };
  await chamar("post", "/integracoes/provedores/mp/conexoes", { campos: { access_token: `TEST-point-${Date.now()}` } });
  await chamar("put", "/financeiro/mercado-pago/point/config", { ativo: true });
  const terminais = (await chamar("get", "/financeiro/mercado-pago/point/terminais")) as { id: string; integrado: boolean }[];
  const terminal = terminais.find((t) => t.integrado);
  expect(terminal, "maquininha integrada no falso").toBeTruthy();
  const cobranca = (await chamar("post", "/financeiro/mercado-pago/point/cobrancas", { lancamento_id: lancamentoId, terminal_id: terminal!.id, chave: crypto.randomUUID() })) as { id: string };
  // o aparelho do falso é um só para a pilha inteira: paga com valor diferente, o que deixa a cobrança em conferência (segue prendendo
  // a conta, sem virar venda no cartão) e o aparelho livre para os outros specs
  const pago = await request.post(base + "/v1/teste/mp/_point", { data: { referencia: cobranca.id, acao: "pagar", valor: "0.01" } });
  expect(pago.ok(), await pago.text()).toBeTruthy();
}

/** Confirma o diálogo «Baixar mesmo assim?» da conta que a maquininha está cobrando. */
export async function confirmarMaquininha(page: Page) {
  const dialogo = page.getByRole("dialog", { name: "Baixar mesmo assim?" });
  await expect(dialogo).toContainText("maquininha");
  await dialogo.getByRole("button", { name: "Baixar mesmo assim" }).click();
}
