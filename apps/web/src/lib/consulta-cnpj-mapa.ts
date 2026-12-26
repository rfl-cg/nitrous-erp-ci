import { ApiError, type Schemas } from "@nitrous/api-client";
import { ehNaoEncontrado } from "./erro.ts";
import { capitalizar } from "./datas.ts";
import { maskCEP, maskPhone } from "./format.ts";
import { mesmaCidade } from "./consulta-cep-mapa.ts";

/**
 * Parte pura da consulta de CNPJ (Receita): normaliza a resposta e mescla nos dados da loja. Fica separada de
 * `consulta-cnpj.ts` (que chama a API) para o teste unitário rodar no Node sem a sessão. TD-02: todas as telas que
 * consultam CNPJ (primeiro acesso, «Configurar o Nitrous», dados da empresa, cadastro de pessoa, dados fiscais da loja)
 * passam por aqui e só decidem quais campos preencher.
 */
export type DadosEmpresa = Schemas["EmpresaDados"];
export type EmpresaReceita = Schemas["Empresa"];

export const titulo = (s: string) => s.toLowerCase().replace(/(^|\s)(\p{L})/gu, (_, a: string, b: string) => a + b.toUpperCase());

/** Junta o que a Receita devolveu aos dados atuais da loja (o que já estava preenchido de e-mail e telefone fica). */
export function mesclarConsultaCNPJ(d: DadosEmpresa, r: EmpresaReceita): DadosEmpresa {
  const n = normalizarReceita(r, { titulo, mascararTelefone: true });
  const { codigo_ibge: _ibge, ...e } = n.endereco;
  return {
    ...d,
    ...e,
    codigo_municipio: mesmaCidade(d, e.cidade, e.uf) ? d.codigo_municipio : "",
    cnae: n.cnae || d.cnae,
    razao_social: n.razao_social,
    fantasia: n.fantasia,
    email: d.email || n.email,
    telefone: d.telefone || n.telefone,
  };
}

/**
 * Nomes próprios com preposição curta em minúscula («Maria da Silva»): é o que o cadastro de pessoas usa. DUP-82: a mesma
 * regra de `consultas.titulo` no Go, provada pela tabela `api/internal/consultas/testdata/titulo.json`: palavra de até 2
 * letras (por caractere, não por unidade UTF-16) em minúscula, menos a primeira; espaços repetidos viram um.
 */
export function tituloNome(s?: string) {
  if (!s) return "";
  return s
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .map((w, i) => ([...w].length > 2 || i === 0 ? capitalizar(w) : w))
    .join(" ");
}

/** Resposta da Receita já normalizada: textos nunca nulos e o alerta de situação calculado uma vez. */
export type ConsultaCNPJ = {
  razao_social: string;
  /** Como veio da Receita (pode ser vazio). */
  nome_fantasia: string;
  /** `nome_fantasia`, ou a razão social quando a Receita não informa. */
  fantasia: string;
  email: string;
  telefone: string;
  cnae: string;
  situacao: string;
  /** Situação diferente de ATIVA. */
  alerta: boolean;
  endereco: { cep: string; logradouro: string; numero: string; complemento: string; bairro: string; cidade: string; uf: string; codigo_ibge: string };
};

export type OpcoesNormalizar = {
  /** Capitaliza logradouro, bairro e fantasia com esta função (o padrão devolve o texto como veio). */
  titulo?: (s: string) => string;
  /** Formata o telefone como «(11) 3333-4444». */
  mascararTelefone?: boolean;
};

export function normalizarReceita(r: EmpresaReceita, o: OpcoesNormalizar = {}): ConsultaCNPJ {
  const tt = o.titulo ?? ((s: string) => s);
  const e = r.endereco;
  const nome = r.nome_fantasia ?? "";
  return {
    razao_social: r.razao_social ?? "",
    nome_fantasia: nome,
    fantasia: tt(nome || r.razao_social || ""),
    email: r.email ?? "",
    telefone: o.mascararTelefone ? maskPhone(r.telefone ?? "") : (r.telefone ?? ""),
    cnae: r.cnae ?? "",
    situacao: r.situacao ?? "",
    alerta: !!r.situacao && r.situacao.toUpperCase() !== "ATIVA",
    endereco: {
      cep: e.cep ?? "",
      logradouro: tt(e.logradouro ?? ""),
      numero: e.numero ?? "",
      complemento: e.complemento ?? "",
      bairro: tt(e.bairro ?? ""),
      cidade: e.cidade ?? "",
      uf: e.uf ?? "",
      codigo_ibge: e.codigo_ibge ?? "",
    },
  };
}

/** Os dados da Receita como o cadastro de uma loja nova os mostra e grava (nomes capitalizados, telefone com máscara). */
export function dadosDaReceita(r: EmpresaReceita): Partial<DadosEmpresa> {
  const base = { cidade: "", uf: "", codigo_municipio: "", cnae: "", email: "", telefone: "" } as DadosEmpresa;
  const { codigo_municipio: _codigo, ...d } = mesclarConsultaCNPJ(base, r);
  return d;
}

const TETOS = { razao_social: 120, fantasia: 120, logradouro: 120, numero: 20, complemento: 60, bairro: 60, cidade: 60, email: 120, telefone: 20 } as const;

/** Corta no tamanho que o cadastro aceita (a Receita às vezes passa): o resto se ajusta depois, em «Dados da empresa». */
export function caberNoCadastro(d: Partial<DadosEmpresa>): Partial<DadosEmpresa> {
  const s: Record<string, unknown> = { ...d };
  for (const [campo, teto] of Object.entries(TETOS)) if (typeof s[campo] === "string") s[campo] = (s[campo] as string).slice(0, teto);
  return s as Partial<DadosEmpresa>;
}

/** «Rua X, 10 · Centro · Salvador/BA · 40020-000». */
export function enderecoEmLinha(d: { logradouro?: string; numero?: string; bairro?: string; cidade?: string; uf?: string; cep?: string }) {
  return [[d.logradouro, d.numero].filter(Boolean).join(", "), d.bairro, [d.cidade, d.uf].filter(Boolean).join("/"), d.cep && maskCEP(d.cep)].filter(Boolean).join(" · ");
}

/** Mensagem de falha da consulta: 404 é «não encontrado»; outro erro da API mostra a própria mensagem. */
export function mensagemErroCNPJ(e: unknown) {
  return ehNaoEncontrado(e) ? "CNPJ não encontrado na Receita. Preencha manualmente." : e instanceof ApiError ? e.message : "Não foi possível consultar agora.";
}
