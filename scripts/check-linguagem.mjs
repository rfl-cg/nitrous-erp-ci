#!/usr/bin/env node
// Guarda da linguagem corporativa (Rafael, 26/12/2026; docs/DESIGN-UI.md §2, «Linguagem corporativa»).
// Reprova expressão coloquial ou título que não se entende sozinho nos textos do sistema: apps/web/src e apps/console/src (.ts/.tsx) e api/internal (.go),
// fora de testes e comentários. O que já existia está em scripts/check-linguagem.teto.json (arquivo -> { max, motivo }); o teto só desce.
// Expressão nova na coluna «Não escreva» do documento entra também em EXPRESSOES, com o texto que a substitui.
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = [["apps/web/src", /\.tsx?$/, /\.test\.|\.gen\./], ["apps/console/src", /\.tsx?$/, /\.test\.|\.gen\./], ["api/internal", /\.go$/, /_test\.go$/]];

// [expressão, o que escrever]. `inteiro` = só quando o texto é exatamente a expressão (título ou botão), entre aspas ou entre tags.
export const EXPRESSOES = [
  ["Conferir o que chegou", "Conferência de recebimento"],
  ["Diferente do pedido", "Itens com divergência"],
  ["Esperar o que faltou", "Manter saldo pendente"],
  ["Dar entrada", "Registrar entrada"],
  ["Falta ligar", "Produtos sem vínculo"],
  ["Já ligados", "Produtos vinculados"],
  ["Sai daqui", "Origem"],
  ["Chega aqui", "Destino"],
  ["O que voltou", "Produtos devolvidos"],
  ["Devolver em", "Forma de restituição"],
  ["Abater do boleto", "Abatimento no boleto"],
  ["Costuma levar", "Compras recorrentes"],
  ["Para resolver", "Pendências"],
  ["Abertas há pouco", "Telas recentes"],
  ["Dinheiro e aprovações", "Financeiro e aprovações"],
  ["Pessoas e acesso", "Usuários e acessos"],
  ["O que você quer mudar", "Buscar configuração"],
  ["Falar o pedido", "Ditar pedido"],
  ["Espere o sinal", "Disponível após a reconexão"],
  ["Sem sinal", "Sem conexão"],
  ["Sentimos sua falta", "texto sem fala na primeira pessoa"],
  ["Oi,", "Olá,"],
  ["Ops", "diga o que falhou"],
  ["a gente", "diga quem faz"],
  ["Nada vem marcado", "Selecione os itens"],
  ["O que trazer", "Dados a importar"],
  ["Nada importado", "Nenhum registro importado"],
  ["Guardando", "Salvando"],
  ["Cole-os de novo", "Informe-os novamente"],
  ["viraram um só", "foram unificados"],
];
// EXPRESSOES_APP vale só para o app (LING-64, parte A). shell/ e ui/celular/ entram quando a CEL-01 chegar ao lote: apagar APP_DEPOIS.
export const EXPRESSOES_APP = [
  ["de novo", "novamente"],
  ["dá para", "é possível"],
  ["dá pra", "é possível"],
  ["deu para", "foi possível"],
  ["à mão", "manualmente"],
  ["Não consegui", "Não foi possível"],
  ["Não conseguimos", "Não foi possível"],
  ["Não achei", "não encontrado (diga o quê)"],
  ["Não achamos", "não encontrado (diga o quê)"],
  ["Não deu", "Não foi possível"],
  ["virou venda", "foi convertido em venda"],
  ["virou a venda", "foi convertido na venda"],
  ["ficou de fora", "não foi incluído"],
  ["ficaram de fora", "não foram incluídos"],
  ["fica de fora", "não é incluído"],
  ["ficam de fora", "não são incluídos"],
  ["somem da lista", "não aparecem na lista"],
  ["Diga o motivo", "Informe o motivo"],
  ["Diga por que", "Informe o motivo"],
  ["pessoa logada", "usuário conectado"],
  ["por aqui", "diga onde (nesta conversa, nesta tela)"],
  ["não bate com", "não confere com"],
  ["não vale", "não é válido ou não se aplica"],
  ["esperando aprovação", "aguardando aprovação"],
  ["Já avisei", "descreva a ação (Marcar como avisado)"],
  ["Escreva o", "Informe"],
  ["Escreva a", "Informe"],
  ["Escreva um", "Informe"],
  ["Peça a", "Solicite"],
  ["Peça ao", "Solicite ao"],
  ["Peça o", "Solicite o"],
  ["Peça um", "Solicite um"],
  ["Peça uma", "Solicite uma"],
  ["nada foi baixado", "nenhuma baixa foi registrada"],
  ["falta chegar", "pendente de recebimento"],
  ["quando chegar", "após o recebimento"],
  ["quem administra", "o administrador"],
  ["pede atenção", "exige atenção"],
  ["pedem atenção", "exigem atenção"],
  ["sozinho", "automaticamente"],
  ["sozinha", "automaticamente"],
];
const APP_DEPOIS = /apps\/web\/src\/(shell|ui\/celular)\//;
export const INTEIROS = [
  ["Certo", "Itens sem divergência, Sucesso ou o nome do que está certo"],
  ["Tudo certo", "diga o que foi concluído"],
  ["Pronto!", "diga o que foi concluído"],
  ["Cheguei", "Registrar chegada"],
  ["Bipar", "Ler código"],
  ["Devendo", "Inadimplentes"],
  ["Feitas", "Entregas concluídas (diga de quê)"],
  ["Acabando", "Estoque baixo"],
  ["Diferente", "Itens com divergência"],
];

const foge = (t) => t.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/ /g, "\\s+");
const L = "\\p{L}\\p{N}_";
const solta = ([e, use]) => ({ e, use, re: new RegExp(`(?<![${L}])${foge(e)}(?![${L}])`, e === "Ops" || e === "Oi," ? "gu" : "giu") });
const REGRAS_APP = EXPRESSOES_APP.map(solta);
const REGRAS = [
  ...EXPRESSOES.map(solta),
  ...INTEIROS.map(([e, use]) => ({ e, use, re: new RegExp("(?<=[\"'`>]\\s*)" + foge(e) + "(?=\\s*[\"'`<])", "gu") })),
];

/** Ocorrências num arquivo: [{ linha, expressao, use, trecho }]. Comentário não conta. `app` liga a lista do app. */
export function analisar(fonte, { app = false } = {}) {
  const src = tira(fonte);
  const linhas = src.split("\n");
  const achados = [];
  for (const { e, use, re } of app ? [...REGRAS, ...REGRAS_APP] : REGRAS) {
    for (const m of src.matchAll(re)) {
      const linha = src.slice(0, m.index).split("\n").length;
      achados.push({ linha, expressao: e, use, trecho: linhas[linha - 1].trim().slice(0, 120) });
    }
  }
  return achados.sort((a, b) => a.linha - b.linha);
}

function levanta(raiz) {
  const uso = {};
  for (const [pasta, extensoes, excluir] of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { extensoes, excluir })) {
      const rel = relative(raiz, arq).split("\\").join("/");
      const a = analisar(readFileSync(arq, "utf8"), { app: rel.startsWith("apps/") && !APP_DEPOIS.test(rel) });
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} «${x.expressao}» → ${x.use}`);
    }
  }
  return uso;
}

export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-linguagem.teto.json"))) {
  const passa = (arq, l, max) => `${arq}: ${l.length} expressão(ões) fora da linguagem corporativa, o teto é ${max} (docs/DESIGN-UI.md §2).\n  ${l.join("\n  ")}`;
  return compararComTeto(levanta(raiz), teto, {
    novo: (arq, l) => passa(arq, l, 0),
    acima: passa,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-linguagem.teto.json.`,
    sumiu: (arq) => `${arq}: sem ocorrências; tire do teto em scripts/check-linguagem.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  if (process.argv[2] === "--gerar-teto") {
    const teto = Object.fromEntries(Object.entries(levanta(raiz)).map(([a, l]) => [a, { max: l.length, motivo: "texto anterior à regra; LING-64 corrige" }]));
    writeFileSync(join(raiz, "scripts", "check-linguagem.teto.json"), JSON.stringify(teto, null, 2) + "\n");
    process.exit(0);
  }
  if (imprimir(verificar(raiz))) process.exit(1);
  console.log("check-linguagem: ok (nenhum texto novo fora da linguagem corporativa)");
}
