export type Novidade = {
  id: string; titulo: string; texto: string; alvo: string; empresas: string[];
  estado: "rascunho" | "publicada" | "retirada"; publicada_em?: string; retirada_em?: string; criado_em: string;
};
export type Pesquisa = {
  id: string; pergunta: string; alvo: string; empresas: string[]; ativa: boolean; criado_em: string; encerrada_em?: string;
  respostas: number; dispensas: number; media?: number;
};
export type RespostasDaPesquisa = { pesquisa: Pesquisa; itens: { empresa: string; nota: number; comentario: string; respondida_em: string }[] };
