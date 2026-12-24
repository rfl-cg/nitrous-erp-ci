export { nomeDoCabecalho } from "@nitrous/api-client";
import { copiarTexto } from "./copiar.ts";
import { fmtData, fmtDataHora, fmtDiaHora, fmtHora } from "./datas.ts";
import { escolherDocumento, modoToque } from "./documentos.ts";
import { abrirNovaAba, avisoPopupBloqueado } from "./novaAba.ts";
import { contagem, plural } from "./plural.ts";

export { abrirNovaAba, avisoPopupBloqueado };

/** Só os dígitos (`null`/`undefined` viram ""); `max` corta o tamanho. NÃO serve para CNPJ alfanumérico: use `docAlfa`/`limparCNPJ`. */
export const digits = (s: string | undefined | null, max?: number) => {
  const d = (s ?? "").replace(/\D/g, "");
  return max === undefined ? d : d.slice(0, max);
};

/** NCM como se lê: 2202.10.00 (o que não tem 8 dígitos fica como veio). */
export const formatarNCM = (n: string) => n.replace(/(\d{4})(\d{2})(\d{2})/, "$1.$2.$3");

// UX-21: leitura do campo de número inteiro (`InputInteiro` em ui/ui.tsx). Moram aqui, ao lado de `digits`, e não em
// lib/numeros.ts, porque o campo está no JS inicial e lib/numeros.ts fica de fora dele de propósito.
/** O que o campo de inteiro aceita: só dígitos e, com `negativo`, um «-» no começo. Colar «1.234» dá «1234»; um negativo colado sem `negativo` dá «0» (não troca o sinal). */
export const textoInteiro = (s: string | undefined | null, negativo = false) => {
  const t = (s ?? "").trim();
  if (!negativo && /^-\s*\d/.test(t)) return "0";
  return (negativo && t.startsWith("-") ? "-" : "") + digits(t);
};
/** Valor do texto do campo de inteiro: vazio (ou só «-») vale `vazio` (ou null); fora de `min`/`max`, ajustado ao limite. */
export const inteiroDoTexto = (s: string, { min, max, vazio }: { min?: number; max?: number; vazio?: number } = {}): number | null => {
  const n = /\d/.test(s) ? Number.parseInt(s, 10) : (vazio ?? null);
  return n === null ? null : Math.min(max ?? Infinity, Math.max(min ?? -Infinity, n));
};

export { contagem, plural };

/** Contagem da seleção em massa: «1 selecionado», «0 selecionados», «3 selecionados» (barra do computador e do celular, DUP-255). */
export const contagemSelecionados = (n: number) => contagem(n, "selecionado", "selecionados");

/** Documento sem pontuação e em maiúsculas: o CNPJ alfanumérico (IN RFB 2.229/2024) tem letras nas 12 primeiras posições. */
export const docAlfa = (s: string | undefined | null) => (s ?? "").toUpperCase().replace(/[^0-9A-Z]/g, "");

// o que o servidor tira antes de procurar a letra: as palavras sem número do começo («meu», «nº») e o rótulo «CPF»/«CNPJ» colado ao número
const ANTES_DO_DOCUMENTO = /^\s*(?:[^\d\s]+\s+)*(?:(?:cpf|cnpj)\b(?:\s*\/\s*(?:cpf|cnpj)\b)?[\s:]*)?/i;
/** Letra com número depois é CNPJ alfanumérico, não CPF (espelha `br.CPFComLetra`: «CPF: 529…» e «529… (meu)» não contam). */
export const cpfComLetra = (s: string | undefined | null) => /[a-z]\D*\d/i.test((s ?? "").replace(ANTES_DO_DOCUMENTO, ""));
/** O que o campo de CPF guarda: só os números; texto colado com letras fica como veio, para o servidor recusar em vez de gravar outro CPF (ROB-138). */
export const cpfDigitado = (s: string) => (cpfComLetra(s) ? s : digits(s));
/** Ao passar para pessoa física, documento com letra é limpo: o campo de CPF mostraria só os números do CNPJ (ROB-138). */
export const documentoAoTrocarTipo = (doc: string | undefined, de: string | undefined, para: string | undefined) =>
  de !== "PF" && para === "PF" && /[A-Z]/.test(docAlfa(doc)) ? "" : doc;

/** CNPJ: 12 posições de letras ou números e 2 dígitos verificadores numéricos. */
export function limparCNPJ(s: string | undefined | null) {
  const v = docAlfa(s).slice(0, 14);
  return v.slice(0, 12) + digits(v.slice(12));
}

const todosIguais = (s: string) => s.split("").every((c) => c === s[0]);

/** Confere os dígitos do CPF (espelha `br.ValidCPF`); o servidor continua a autoridade. */
export function validarCPF(s: string | undefined | null) {
  const d = digits(s);
  if (d.length !== 11 || todosIguais(d)) return false;
  for (const n of [9, 10]) {
    let soma = 0;
    for (let i = 0; i < n; i++) soma += Number(d[i]) * (n + 1 - i);
    let dv = (soma * 10) % 11;
    if (dv === 10) dv = 0;
    if (dv !== Number(d[n])) return false;
  }
  return true;
}

/** Caracteres que o `br.ValidCNPJ` aceita na entrada (`docPermitido`): letras e números ASCII, «.», «/», «-» e espaço. */
const CNPJ_PERMITIDO = /^[0-9A-Za-z./\- ]*$/;

/**
 * Confere o CNPJ numérico e o alfanumérico (espelha `br.ValidCNPJ`): valor do caractere = código ASCII - 48.
 * Não «limpa» em silêncio como `limparCNPJ` (que corta em 14 e descarta o resto, bom para a máscara ao digitar):
 * caractere fora de `CNPJ_PERMITIDO` ou documento sem exatamente 14 posições é inválido, como no Go (ROB-110).
 */
export function validarCNPJ(s: string | undefined | null) {
  if (!CNPJ_PERMITIDO.test(s ?? "")) return false;
  const d = docAlfa(s);
  if (d.length !== 14 || todosIguais(d) || !/^\d\d$/.test(d.slice(12))) return false;
  const pesos = [
    [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2],
    [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2],
  ];
  return pesos.every((w) => {
    const soma = w.reduce((acc, k, i) => acc + (d.charCodeAt(i) - 48) * k, 0);
    const r = soma % 11;
    return (r < 2 ? 0 : 11 - r) === Number(d[w.length]);
  });
}

export function formatDoc(d?: string | null) {
  const v = docAlfa(d);
  if (v.length === 11 && /^\d+$/.test(v)) return v.replace(/(\d{3})(\d{3})(\d{3})(\d{2})/, "$1.$2.$3-$4");
  if (v.length === 14) return `${v.slice(0, 2)}.${v.slice(2, 5)}.${v.slice(5, 8)}/${v.slice(8, 12)}-${v.slice(12)}`;
  return d ?? "";
}

/** Máscara progressiva enquanto digita. */
export function maskCPF(s: string) {
  const v = digits(s).slice(0, 11);
  return v.replace(/(\d{3})(\d)/, "$1.$2").replace(/(\d{3})(\d)/, "$1.$2").replace(/(\d{3})(\d{1,2})$/, "$1-$2");
}
/** Máscara do CNPJ (numérico ou alfanumérico): aceita letras e converte para maiúsculas. */
export function maskCNPJ(s: string) {
  const v = limparCNPJ(s);
  const partes = [v.slice(0, 2), v.slice(2, 5), v.slice(5, 8)];
  let out = partes[0];
  if (partes[1]) out += `.${partes[1]}`;
  if (partes[2]) out += `.${partes[2]}`;
  if (v.length > 8) out += `/${v.slice(8, 12)}`;
  if (v.length > 12) out += `-${v.slice(12)}`;
  return out;
}
export function maskCEP(s: string) {
  const v = digits(s).slice(0, 8);
  return v.length > 5 ? `${v.slice(0, 5)}-${v.slice(5)}` : v;
}
export function maskPhone(s: string) {
  const v = digits(s).slice(0, 11);
  if (v.length <= 2) return v;
  if (v.length <= 6) return `(${v.slice(0, 2)}) ${v.slice(2)}`;
  if (v.length <= 10) return `(${v.slice(0, 2)}) ${v.slice(2, 6)}-${v.slice(6)}`;
  return `(${v.slice(0, 2)}) ${v.slice(2, 7)}-${v.slice(7)}`;
}

const brlFmt = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });

/** Moeda BRL com centavos: 1234.5 → «R$ 1.234,50»; null, undefined ou "" → «—». */
export const brl = (n: number | string | null | undefined) => (n === null || n === undefined || n === "" ? "—" : brlFmt.format(Number(n)));

const brlUnitFmt = new Map<number, Intl.NumberFormat>();
/**
 * UX-20: valor UNITÁRIO (preço e custo por unidade) com as casas de Configurações › Gerais: mínimo de 2, até `casas`
 * (0,3333 com 4 casas; 12,50 continua «R$ 12,50»). Com 2 casas (padrão) é idêntico a `brl`. Total e saldo continuam em `brl`.
 */
export const brlUnit = (n: number | string | null | undefined, casas = 2) => {
  if (n === null || n === undefined || n === "") return "—";
  const max = Math.max(2, Math.min(casas, 8));
  let f = brlUnitFmt.get(max);
  if (!f) brlUnitFmt.set(max, (f = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2, maximumFractionDigits: max })));
  return f.format(Number(n));
};

/** Opções dos formatadores de data e hora abaixo (DUP-168): `tz` fixa o fuso («FUSO_BRASILIA»); `vazio` é o texto quando não há data. */
export type OpcoesDataBR = { tz?: string; vazio?: string };

/** «Se tem data, formata; senão traço»: a moldura única dos formatadores de `lib/datas.ts` (DUP-168). Não reescreva `iso ? fmtX(iso) : "—"` na tela. */
const ouVazio = (iso: string | null | undefined, fmt: (iso: string, tz?: string) => string, { tz, vazio = "—" }: OpcoesDataBR = {}) => (iso ? fmt(iso, tz) : vazio);

/** «31/12/2026»; sem data, «—» (ou `vazio`). */
export const dataBR = (iso?: string | null, o?: OpcoesDataBR) => ouVazio(iso, fmtData, o);
/** «31/12/2026 14:05»; sem data, «—» (ou `vazio`). */
export const dataHoraBR = (iso?: string | null, o?: OpcoesDataBR) => ouVazio(iso, fmtDataHora, o);
/** «14:05»; sem data, «—» (ou `vazio`). */
export const horaBR = (iso?: string | null, o?: OpcoesDataBR) => ouVazio(iso, fmtHora, o);
/** «31/12 14:05» (dia e hora, sem ano); sem data, «—» (ou `vazio`). */
export const diaHoraBR = (iso?: string | null, o?: OpcoesDataBR) => ouVazio(iso, fmtDiaHora, o);

export function iniciais(nome: string) {
  const p = nome.split(/\s+/).filter((w) => w.length > 2);
  return ((p[0]?.[0] ?? nome[0] ?? "?") + (p[1]?.[0] ?? "")).toUpperCase();
}

/** Iniciais num círculo antes do nome, nas listas com cliente (RV-06). Vão em atributos e o CSS (`[data-ini]`)
 * desenha o círculo; o texto da célula não muda. O tom (1 a 5) sai do nome, sempre o mesmo para a mesma pessoa. */
export function iniciaisAttrs(nome: string | null | undefined) {
  const n = (nome ?? "").trim();
  if (!n) return {};
  let h = 0;
  for (const c of n) h = (h * 31 + c.charCodeAt(0)) | 0;
  return { "data-ini": iniciais(n), "data-tom": String((Math.abs(h) % 5) + 1) };
}

/** Separa «R$» (ou «-R$») do número: o símbolo fica menor e em cinza, o olho lê o número primeiro (RV-05, RV-06). */
const MOEDA = /^(-?)(R\$\s?)(.*)$/;
export const separarMoeda = (t: string) => {
  const m = MOEDA.exec(t);
  return m ? { sinal: m[1], moeda: m[2], num: m[3] } : { sinal: "", moeda: "", num: t };
};

export function salvarArquivo(blob: Blob, nome: string) {
  if (modoToque() && /\.(pdf|xml)$/i.test(nome)) {
    escolherDocumento({ arquivo: new File([blob], nome, { type: blob.type || (/\.pdf$/i.test(nome) ? "application/pdf" : "application/xml") }) });
    return;
  }
  baixarArquivo(blob, nome);
}

export function baixarArquivo(blob: Blob, nome: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = nome;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/**
 * Abre o arquivo numa aba nova (computador) e revoga a URL depois de `tempoMs` (60 s por padrão).
 * `aba`: aba em branco aberta antes de um `await`, para não cair no bloqueador de pop-up; recebe a URL.
 * `semNoopener`: mantém o opener até `aoAbrir` ligar a página (ex.: botão Imprimir do DANFSe).
 * `seBloqueada`: o que fazer quando o navegador não deixa abrir (recebe a URL).
 * No toque, quem chama decide (salvarArquivo / escolherDocumento): o seletor do aparelho é melhor que aba.
 */
export function abrirBlobEmAba(
  blob: Blob,
  opcoes: { tempoMs?: number; aba?: Window | null; semNoopener?: boolean; aoAbrir?: (w: Window) => void; seBloqueada?: (url: string) => void } = {},
) {
  const url = URL.createObjectURL(blob);
  if (opcoes.aba !== undefined) {
    // Aba aberta antes de um await: só recebe a URL (o bloqueio, se houve, já aconteceu lá).
    const w = opcoes.aba;
    if (w) w.location.href = url;
    if (w) opcoes.aoAbrir?.(w);
    else opcoes.seBloqueada?.(url);
  } else {
    // Sem seBloqueada o blob não navega a página atual (ao contrário do padrão de abrirNovaAba).
    const w = abrirNovaAba(url, { semNoopener: opcoes.semNoopener, seBloqueada: opcoes.seBloqueada ?? (() => {}) });
    if (w) opcoes.aoAbrir?.(w);
  }
  setTimeout(() => URL.revokeObjectURL(url), opcoes.tempoMs ?? 60_000);
}

export const situacaoLabel: Record<string, string> = { novo: "Novo", em_dia: "Em dia", a_vencer: "A vencer", atrasado: "Atrasado" };
// COM-02: situação do fornecedor para compras (só em espera e bloqueado ganham etiqueta)
export const compraSituacaoClass: Record<string, string> = { em_espera: "s-vencer", bloqueado: "s-cancel" };
export const compraSituacaoLabel: Record<string, string> = { liberado: "Liberado", em_espera: "Em espera", bloqueado: "Bloqueado" };
export const situacaoClass: Record<string, string> = { novo: "s-novo", em_dia: "s-ok", a_vencer: "s-vencer", atrasado: "s-atraso" };

/** Compartilha somente dados fornecidos pelo fluxo; nunca inventa URL publica. */
export async function compartilhar(dados: ShareData): Promise<string> {
  try {
    if (navigator.share && (!dados.files || navigator.canShare?.({ files: dados.files }))) {
      await navigator.share(dados);
      return "Compartilhado.";
    }
    if (dados.files?.length) {
      for (const arquivo of dados.files) baixarArquivo(arquivo, arquivo.name);
      return "Arquivo baixado.";
    }
    if (!(await copiarTexto(dados.url ?? dados.text ?? ""))) throw new Error("Não foi possível copiar.");
    return "Link ou texto copiado.";
  } catch (erro) {
    if (erro instanceof DOMException && erro.name === "AbortError") return "";
    throw erro;
  }
}
