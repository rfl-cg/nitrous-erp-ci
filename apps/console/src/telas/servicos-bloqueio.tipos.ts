// SAAS-03: respostas das rotas do bloqueio de serviços e das liberações.
export type PreviaBloqueio = {
  ativo: boolean;
  versao: string;
  afetadas: { empresa_id: string; empresa: string; servicos: { codigo: string; nome: string; usos: number }[] }[];
  isentas: { empresa_id: string; empresa: string; motivo: "teste" | "situacao" | "sem_limites" | "liberacao_manual" }[];
  cobertas: number;
  desde: string;
};
export type Observacoes = {
  itens: { empresa_id: string; empresa: string; servico: string; canal: "http" | "mcp" | "job"; dia: string; contagem: number }[];
  total: number;
  pagina: number;
  por_pagina: number;
};
export type Liberacoes = {
  itens: { id: string; empresa_id: string; empresa: string; servico: string; origem: "adicional" | "manual" | "cupom"; ate?: string; motivo: string }[];
  total: number;
  pagina: number;
  por_pagina: number;
};
