import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { sqlNoBanco } from "./helpers/banco";
import { entrar, SENHA } from "./helpers/empresa";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";

test("link simulado só decide ao confirmar", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "link-aprov", empresa: "Link E2E", nome: "Dono Link", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  const acoes: string[] = [];
  await page.route("**/v1/aprovacoes/link", async route => {
    const r = route.request();
    expect(r.method()).toBe("POST");
    acoes.push(r.postDataJSON().acao);
    await route.fulfill({ json: { tipo: "venda", alvo_numero: 21, loja_nome: "Matriz", valor: "200.00" } });
  });
  await page.goto("/a#abcdefghijklmnopqrstuv");
  const aprovar = page.getByRole("button", { name: "Aprovar", exact: true });
  await expect(aprovar).toBeVisible();
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page);
  }
  expect(acoes).toEqual(["consultar"]);
  await aprovar.click();
  await expect(page.getByText("Decisão registrada")).toBeVisible();
  expect(acoes).toEqual(["consultar", "aprovar"]);
});

// PERM-15 de ponta a ponta, sem simulador nem rota trocada: o aprovador nomeado no nível recebe o link por e-mail (Mailpit), abre na própria conta,
// decide uma vez e o mesmo link deixa de valer. Precisa do banco da pilha para ligar o módulo (como o spec dos limites).
test("link por e-mail chega ao aprovador e vale uma vez", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "link-real", empresa: "Link Real E2E", nome: "Dono Link Real", base }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Aprova por link", permissoes: ["alcada.aprovar", "alcada.ver"] });
  const aprovador = "ap." + dono.email;
  await dono.post("/funcionarios", { nome: "Aprovador Link", email: aprovador, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const ligou = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ligou, "sem E2E_DB_LIMITES (acesso ao banco da pilha) para ligar o módulo");
  sqlNoBanco(`UPDATE users SET email_confirmado = true WHERE email = '${aprovador}'`, process.env.E2E_DB_LIMITES);
  const opcoes = await dono.get("/config/alcada/opcoes");
  const pessoa = opcoes.pessoas.find((p: { nome: string }) => p.nome === "Aprovador Link");
  await dono.put("/config/alcada/opcoes", { links_por_mensagem: true, exportacao: { marca: false, motivo_acima: null, aprovar_acima: null } });
  await dono.put("/config/alcada", { tipo: "venda", limite: "10,00", ativo: true, fluxo: { niveis: [{ quem: "pessoa", id: pessoa.id }], canal: "email" } });
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Link" });
  const item = await dono.post("/produtos", { nome: "Arroz", custo: "10", lojas: [{ loja_id: loja, atual: "8" }] });
  const pedido = await dono.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", condicao: "avista", itens: [{ item_id: item.id, quantidade: "1", valor_unit: "500,00" }] });
  const ap = await dono.post("/aprovacoes", { tipo: "venda", alvo_id: pedido.id, motivo: "Venda grande" });
  let texto = "";
  await expect.poll(async () => {
    const lista = await emailsPara(request, aprovador);
    const nova = lista.find((m) => m.Subject.includes("aprovação"));
    texto = nova ? await textoDoEmail(request, nova.ID) : "";
    return /\/a#[\w-]{22}/.test(texto);
  }, { timeout: 30_000 }).toBe(true);
  const token = /\/a#([\w-]{22})/.exec(texto)![1];
  await entrar(page, aprovador, { exato: true, aguardarSaida: true });
  await page.goto("/a#" + token);
  await expect(page.getByRole("button", { name: "Aprovar", exact: true })).toBeVisible();
  await semRolagemLateral(page);
  await page.getByRole("button", { name: "Aprovar", exact: true }).click();
  await expect(page.getByText("Decisão registrada")).toBeVisible();
  await expect(page).toHaveURL(/\/a$/);
  const aprovadas = await dono.get("/aprovacoes?estado=aprovada");
  expect(aprovadas.items.map((a: { id: string }) => a.id)).toContain(ap.id);
  await page.goto("/a#" + token);
  await expect(page.getByText("Link indisponível ou vencido.")).toBeVisible();
});
