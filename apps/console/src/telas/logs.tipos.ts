// Contrato de /v1/plataforma/registros (REG-03, docs/notas-pacote/reg-03.md).
export type Gravidade = "erro" | "aviso" | "info";

export type Registro = {
  id: string;
  fonte: string;
  quando: string;
  gravidade: Gravidade;
  tipo: string;
  area: string;
  area_nome: string;
  acao: string;
  rotulo: string;
  resultado: string;
  codigo_erro?: string;
  empresa?: string;
  empresa_nome?: string;
  loja?: string;
  usuario?: string;
  agente?: string;
  canal?: string;
  objeto_tipo?: string;
  objeto?: string;
  operacao?: string;
};

/** Fontes da consulta (a API manda só o código; os registros técnicos não são uma fonte de verdade). */
export type NomeFonte = "alteracoes" | "acessos" | "integracoes" | "banco" | "notas" | "console" | "eventos" | "entregas" | "tecnicos";
export type Fonte = { fonte: NomeFonte; nome: string; disponivel: boolean; motivo?: string };
export type Area = { area: string; nome: string };

export type PaginaRegistros = {
  items: Registro[];
  total: number;
  total_exato: boolean;
  page: number;
  per_page: number;
  de: string;
  ate: string;
  fontes: Fonte[];
  areas_filtro: Area[];
};

export type ResumoRegistros = {
  de: string;
  ate: string;
  intervalo: "hora" | "dia";
  total: number;
  erros: number;
  avisos: number;
  areas: number;
  areas_filtro: Area[];
  pontos: { inicio: string; info: number; aviso: number; erro: number }[];
  erros_por_area: { area: string; nome: string; total: number }[];
  fontes: Fonte[];
};

export type Passo = Registro & { deslocamento_ms: number; operacao_origem?: string };
export type CaminhoOperacao = { operacao: string; passos: Passo[]; cortado: boolean; fontes: Fonte[] };
