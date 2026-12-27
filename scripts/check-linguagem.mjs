#!/usr/bin/env node
// Guarda da linguagem corporativa (Rafael, 26/12/2026; docs/DESIGN-UI.md §2, «Linguagem corporativa»).
// Reprova expressão coloquial ou título que não se entende sozinho nos textos do sistema: apps/web/src e apps/console/src (.ts/.tsx) e api/internal (.go),
// fora de testes e comentários. O que já existia está em scripts/check-linguagem.teto.json (arquivo -> { max, motivo }); o teto só desce.
// Expressão nova na coluna «Não escreva» do documento entra também em EXPRESSOES, com o texto que a substitui.
// EXPRESSOES_GO vale para os textos do servidor (LING-64, parte B) e, somada a EXPRESSOES_APP, para o app e o console. Linha de log (slog) não é texto de pessoa.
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
export const EXPRESSOES_GO = [
  ["de novo", "novamente"],
  ["dá para", "é possível"],
  ["dá pra", "é possível"],
  ["deu para", "foi possível"],
  ["à mão", "manualmente"],
  ["Não consegui", "Não foi possível"],
  ["Não conseguimos", "Não foi possível"],
  ["Não achei", "não encontrado (diga o quê)"],
  ["Não achamos", "não encontrado (diga o quê)"],
  ["virou venda", "foi convertido em venda"],
  ["virou a venda", "foi convertido na venda"],
  ["ficou de fora", "não foi incluído"],
  ["ficaram de fora", "não foram incluídos"],
  ["Diga o motivo", "Informe o motivo"],
  ["pessoa logada", "usuário conectado"],
  ["por aqui", "diga onde (nesta conversa, nesta tela)"],
  ["não bate com", "não confere com"],
  ["não vale", "não é válido ou não se aplica"],
  ["fica de fora", "não é incluído"],
  ["ficam de fora", "não são incluídos"],
  ["somem da lista", "não aparecem na lista"],
  ["esperando aprovação", "aguardando aprovação"],
  ["pediu para esperar", "diga o que houve (ex.: limitou o número de chamadas)"],
  // revisão da LING-64 B (lote 64)
  ["Diga por que", "Informe o motivo"],
  ["Nem a aprovação", "A aprovação não autoriza"],
  ["Ligue colunas", "Vincule colunas"],
  ["Já avisei", "descreva a ação (registrar que o cliente foi avisado)"],
  ["Escreva o", "Informe"],
  ["Escreva a", "Informe"],
  ["Escreva um", "Informe"],
  ["Escreva de", "Informe um texto de"],
  ["vai até", "máximo de (diga de quê)"],
  ["Peça a", "Solicite"],
  ["Peça ao", "Solicite ao"],
  ["Peça à", "Solicite à"],
  ["Peça o", "Solicite o"],
  ["Peça um", "Solicite um"],
  ["Peça uma", "Solicite uma"],
  ["peça novamente", "solicite novamente"],
  ["peça no", "solicite no"],
  ["peça que", "solicite que"],
  ["trava a edição", "bloqueia a edição"],
  ["solta os vínculos", "remove os vínculos"],
  ["nada foi baixado", "nenhuma baixa foi registrada"],
  ["falta chegar", "pendente de recebimento"],
  ["quando chegar", "após o recebimento"],
  ["produto já chegou", "produto já recebido"],
  ["que chegou", "recebido (mercadoria ou documento)"],
  ["Quanto chegou", "Quantidade recebida"],
  ["já chegou acima", "já recebido acima"],
  ["A nota chegou", "A nota foi recebida"],
  ["CT-e chegou", "CT-e foi recebido"],
  ["A empresa ligou", "A empresa ativou"],
  ["não ligou", "não ativou"],
  ["true liga", "true ativa"],
  ["Teste e ligue", "Teste e ativação"],
  ["não liga", "não pode ser ativado"],
  ["liga cada um", "vincula cada um"],
  ["liga o retorno", "associa o retorno"],
  ["liga este arquivo", "vincula este arquivo"],
  ["ligar a criptografia", "ativar a criptografia"],
  ["Religar um", "Reativar um"],
  ["depois de religar", "depois de reativar"],
  ["testes de e-mail seguidos", "testes de e-mail em sequência"],
  ["convites seguidos", "convites em sequência"],
  ["Por onde saem", "Meio de envio"],
  ["pelo de hoje", "o valor atual"],
  ["ou à frente", "ou posterior"],
  ["também vale", "também é aceito"],
  ["exportações demais", "limite de exportações"],
];

// O app cobra a lista do servidor e mais estas. shell/ e ui/celular/ entram quando a CEL-01 chegar ao lote: apagar APP_DEPOIS.
export const EXPRESSOES_APP = [
  ...EXPRESSOES_GO,
  ["Não deu", "Não foi possível"],
  ["quem administra", "o administrador"],
  ["pede atenção", "exige atenção"],
  ["pedem atenção", "exigem atenção"],
  ["sozinho", "automaticamente"],
  ["sozinha", "automaticamente"],
];
// Palavras soltas do app e do console. Só contam dentro de texto de tela (entre tags ou em texto com espaço ou inicial maiúscula):
// nome de função, chave e classe CSS ficam de fora. Uso legítimo entra no teto, com o motivo.
export const PALAVRAS_APP = [
  ["trocar", "Alterar («Trocar» vale só na troca de mercadoria, de loja ou de empresa)"],
  ["escolher", "Selecionar"],
  ["escolha", "Selecione (verbo) ou Seleção (nome)"],
  ["escolhid[oa]s?", "Selecionado"],
  ["apagar", "Excluir"],
  ["apagad[oa]s?", "Excluído"],
  ["guardar", "Salvar ou armazenar"],
  ["guardad[oa]s?", "Salvo ou armazenado"],
  ["mudar", "Alterar"],
  ["mudou", "foi alterado"],
  ["mudanças?", "Alteração"],
  ["desligar", "Desativar"],
  ["desligad[oa]s?", "Desativado"],
  ["ligada", "Ativada"],
  ["o sinal", "a conexão"],
  ["errad[oa]s?", "Incorreto"],
];
/** Só quando o texto inteiro é a palavra: título de coluna ou rótulo que não diz de que se trata. */
export const INTEIROS_APP = [
  ["Antes", "diga de quê (Valor atual, Situação anterior)"],
  ["Depois", "diga de quê (Novo valor, Adiar)"],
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
const REGRAS_GO = EXPRESSOES_GO.map(solta);
const REGRAS = [
  ...EXPRESSOES.map(solta),
  ...INTEIROS.map(([e, use]) => ({ e, use, re: new RegExp("(?<=[\"'`>]\\s*)" + foge(e) + "(?=\\s*[\"'`<])", "gu") })),
];

const PALAVRAS = PALAVRAS_APP.map(([e, use]) => ({ e, use, re: new RegExp(`(?<![${L}.\\-/])(?:${e.replace(/ /g, "\\s+")})(?![${L}\\-/(\\[]|\\.\\p{L})`, "giu") }));
const INTEIROS_DO_APP = INTEIROS_APP.map(([e, use]) => ({ e, use, re: new RegExp("(?<=[\"'`>]\\s*)" + foge(e) + "(?=\\s*[\"'`<])", "gu") }));

// Trechos que a pessoa lê: texto entre aspas com espaço ou inicial maiúscula (menos classe CSS, teste e seletor) e texto entre tags.
const LITERAL = /"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|`(?:[^`\\]|\\.)*`/gu;
const ENTRE_TAGS = /(?<![=\-])[>}]([^<>{}]+)(?=[<{])/gu;
const ATRIBUTO_TECNICO = /(?:className|class|data-testid|testid|data-ui|key|id|to|href|src|type|name)\s*=\s*\{?\s*$/;
const CODIGO = /[;=]|&&|\|\||=>|\w\(|\)\s*$|^\s*(?:else|catch|finally)\b|^\s*,?\s*[\w$]+\??:\s*$/u;
function trechosDeTela(src) {
  const saida = [];
  for (const m of src.matchAll(LITERAL)) {
    const texto = m[0].slice(1, -1).replace(/\$\{[^{}]*\}/g, (v) => " ".repeat(v.length));
    if (!/\s/.test(texto.trim()) && !/^\p{Lu}/u.test(texto)) continue;
    if (ATRIBUTO_TECNICO.test(src.slice(Math.max(0, m.index - 30), m.index))) continue;
    saida.push({ inicio: m.index + 1, texto });
  }
  for (const m of src.matchAll(ENTRE_TAGS)) if (!CODIGO.test(m[1]) && !/["'`]/.test(m[1])) saida.push({ inicio: m.index + 1, texto: m[1] });
  return saida;
}

/** Ocorrências num arquivo: [{ linha, expressao, use, trecho }]. Comentário não conta. `go` liga a lista do servidor; `app`, a do app. */
export function analisar(fonte, { go = false, app = false } = {}) {
  const limpo = tira(fonte);
  const src = go ? limpo.replace(/^.*\bslog\.(?:Debug|Info|Warn|Error)(?:Context)?\(.*$/gm, "") : limpo;
  const linhas = src.split("\n");
  const achados = [];
  for (const { e, use, re } of [...REGRAS, ...(go ? REGRAS_GO : []), ...(app ? REGRAS_APP : [])]) {
    for (const m of src.matchAll(re)) {
      const linha = src.slice(0, m.index).split("\n").length;
      achados.push({ linha, expressao: e, use, trecho: linhas[linha - 1].trim().slice(0, 120) });
    }
  }
  if (app) {
    const poe = (indice, e, use) => {
      const linha = src.slice(0, indice).split("\n").length;
      achados.push({ linha, expressao: e, use, trecho: linhas[linha - 1].trim().slice(0, 120) });
    };
    for (const { inicio, texto } of trechosDeTela(src)) for (const { e, use, re } of PALAVRAS) for (const m of texto.matchAll(re)) poe(inicio + m.index, e, use);
    for (const { e, use, re } of INTEIROS_DO_APP) for (const m of src.matchAll(re)) poe(m.index, e, use);
  }
  return achados.sort((a, b) => a.linha - b.linha);
}

function levanta(raiz) {
  const uso = {};
  for (const [pasta, extensoes, excluir] of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { extensoes, excluir })) {
      const rel = relative(raiz, arq).split("\\").join("/");
      const a = analisar(readFileSync(arq, "utf8"), { go: arq.endsWith(".go"), app: rel.startsWith("apps/") && !APP_DEPOIS.test(rel) });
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
