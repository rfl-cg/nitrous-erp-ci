export type Area = "servidor" | "interface";
export type MotivoAtualizacao = "" | "seguranca" | "correcoes" | "recursos" | "maior";
export type Gravidade = "" | "baixa" | "moderada" | "alta" | "critica";
export type Risco = "" | "baixo" | "medio" | "alto";

export type Componente = {
  ecossistema: "go" | "npm" | "postgres";
  nome: string;
  titulo: string;
  descricao: string;
  area: Area;
  atual: string;
  nova: string;
  motivo: MotivoAtualizacao;
  gravidade: Gravidade;
  risco: Risco;
  falhas: string[];
  link: string;
  issue?: number;
  issue_link?: string;
  conferido_em?: string;
};

export type AtualizacoesPagina = {
  ativo: boolean;
  resumo: {
    total: number;
    em_dia: number;
    falhas_seguranca: number;
    pior_gravidade: Gravidade;
    recomendadas: number;
    sem_urgencia: number;
    sem_comparacao: number;
    conferido_em?: string;
    falhas_sem_conferencia: number;
    falhas_conferidas_em?: string;
  };
  fontes: { codigo: string; nome: string; disponivel: boolean; atualizado_em?: string }[];
  itens: Componente[];
  total: number;
  pagina: number;
  por_pagina: number;
};
