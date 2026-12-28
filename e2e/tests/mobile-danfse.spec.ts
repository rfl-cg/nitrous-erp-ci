import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { cnpjUnico, configFiscal, configNfse, INFO_NFE_SIMPLES } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";

// X-21: o DANFSe (HTML A4 gerado do XML autorizado) também se lê e se imprime bem no celular e no tablet:
// sem rolagem lateral, QR e botão Imprimir com tamanho de toque, marca d'água dentro da folha e uma página no PDF.
// Roda no computador e em todos os perfis de toque (o nome mobile-*.spec.ts liga todos).

test("DANFSe: leitura sem rolagem lateral, QR, marca de homologação e uma página", async ({ page, request }, info) => {
  const p = perfil(info);
  const { put, post, resposta } = await empresaPorApi(request, { prefixo: "danfse", empresa: "DANFSe Mobile E2E", nome: "Operador DANFSe", base }, info);
  await put("/fiscal/config", configFiscal("Serviços DANFSe Ltda", "Serviços DANFSe", cnpjUnico()));
  // o emissor simulado lembra os IdDPS (CNPJ, série e número) de todas as empresas enquanto a API está no ar: CNPJ e série próprios por rodada
  await put("/fiscal/nfse/config", configNfse({ infoComplementar: INFO_NFE_SIMPLES }));
  const cli = await post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
    enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
  });
  const nota = await post("/fiscal/nfse", {
    // pior caso da NT 008: descrição e informações complementares nos limites (truncadas com reticências); ainda tem que caber em uma página
    descricao: "Consultoria em sistemas sob demanda. ".repeat(40), informacoes: "Informação complementar do pedido. ".repeat(54), codigo_tributacao: "010101", valor_servicos: "1500.00", aliquota_iss: "2.00", tomador: { pessoa_id: cli.id },
  });
  const emitida = await post(`/fiscal/nfse/${nota.id}/emitir`, {});
  expect(emitida.status).toBe("aprovada");

  const res = await resposta("GET", `/fiscal/nfse/${nota.id}/danfse`);
  expect(res.ok()).toBeTruthy();
  await page.setViewportSize({ width: p.largura, height: info.project.use.viewport?.height ?? 800 });
  await page.setContent(await res.text());

  await expect(page.locator(".marca")).toHaveText("SEM VALOR FISCAL");
  await expect(page.locator("body")).toContainText("NFS-e SEM VALIDADE JURÍDICA");
  const qr = await page.locator(".qr svg").boundingBox();
  expect(qr && qr.width >= 76 && qr.height >= 76).toBeTruthy(); // 22 mm: bem acima do mínimo de 1,52 cm da NT
  const botao = await page.getByRole("button", { name: "Imprimir" }).boundingBox();
  conferirAlturaDeToque(botao?.height ?? 0);
  // sem rolagem lateral: nem da página, nem de um bloco que estoure a folha (a marca d'água gira dentro do .doc, que corta o excesso)
  await semRolagemLateral(page, { referencia: "janela" });
  const estouro = await page.evaluate(() => [...document.querySelectorAll(".sec")].filter((e) => e.scrollWidth > e.clientWidth + 1).length);
  expect(estouro).toBe(0);

  // impressão: uma única página A4, qualquer que seja o tamanho da janela
  const pdf = await page.pdf({ format: "A4", printBackground: true, preferCSSPageSize: true });
  expect((pdf.toString("latin1").match(/\/Type\s*\/Page[^s]/g) ?? []).length).toBe(1);
});
