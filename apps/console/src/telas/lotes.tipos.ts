// Espelho das respostas de /v1/plataforma/lotes e /publicacoes (api/internal/plataforma/lotes.go).
export type EstadoLote = "planejado" | "em_construcao" | "em_revisao" | "em_teste" | "aguardando_publicacao" | "publicado";

export type Lote = { numero: number; titulo: string; estado: EstadoLote; pacotes_prontos: number; pacotes_total: number; previsao?: string; falta?: string };

export type QuadroLotes = {
  configurado: boolean;
  falta: string[];
  disponivel: boolean;
  lido_em?: string;
  problema?: string;
  tentar_apos?: string;
  placar?: { atualizado_em: string; previsao?: string; lotes: Lote[] };
};

export type Publicacao = { versao: string; titulo?: string; link?: string; migration: string; ambiente: string; primeira_subida: string; no_ar: boolean };

export type Publicacoes = { itens: Publicacao[]; total: number; pagina: number; por_pagina: number };
