/** Tabela única das 27 UFs, na ordem alfabética do nome do estado (a ordem que as telas de cadastro mostram). */
const TABELA_UFS = [
  ["AC", "Acre"], ["AL", "Alagoas"], ["AP", "Amapá"], ["AM", "Amazonas"], ["BA", "Bahia"], ["CE", "Ceará"], ["DF", "Distrito Federal"],
  ["ES", "Espírito Santo"], ["GO", "Goiás"], ["MA", "Maranhão"], ["MT", "Mato Grosso"], ["MS", "Mato Grosso do Sul"], ["MG", "Minas Gerais"],
  ["PA", "Pará"], ["PB", "Paraíba"], ["PR", "Paraná"], ["PE", "Pernambuco"], ["PI", "Piauí"], ["RJ", "Rio de Janeiro"],
  ["RN", "Rio Grande do Norte"], ["RS", "Rio Grande do Sul"], ["RO", "Rondônia"], ["RR", "Roraima"], ["SC", "Santa Catarina"],
  ["SP", "São Paulo"], ["SE", "Sergipe"], ["TO", "Tocantins"],
] as const;

/** As 27 UFs na ordem do nome do estado (AC AL AP AM BA …), como os cadastros mostram. */
export const UFS_POR_NOME: string[] = TABELA_UFS.map(([sigla]) => sigla);

/** As 27 UFs em ordem alfabética da sigla, derivada da tabela única (mesma lista de `platform/br/uf.go`). */
export const UFS: string[] = [...UFS_POR_NOME].sort();
