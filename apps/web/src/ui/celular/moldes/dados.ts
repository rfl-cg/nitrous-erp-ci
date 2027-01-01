// Dados fictícios da página de conferência: nomes longos de verdade, valores grandes e datas fixas no passado
// (o título do grupo não pode depender do dia em que o teste roda).

export type Conta = { id: string; nome: string; loja: string; valor: number; dia: string; situacao: "recebida" | "aberta" | "atrasada" };

const NOMES = [
  "Comercial de Alimentos e Bebidas São Sebastião do Vale Encantado Ltda.",
  "Maria Aparecida dos Santos Oliveira",
  "Mercadinho Boa Esperança",
  "Distribuidora Ypê Norte",
  "Ana",
  "Padaria e Confeitaria Pão Quente da Praça Central",
];
const DIAS = ["2025-03-12", "2025-03-11", "2025-03-10", "2025-03-07"];
const SITUACOES = ["recebida", "aberta", "atrasada"] as const;

export const CONTAS: Conta[] = Array.from({ length: 90 }, (_, i) => ({
  id: `c${i + 1}`,
  nome: i < NOMES.length ? NOMES[i] : `${NOMES[i % NOMES.length]} ${i + 1}`,
  loja: i % 2 ? "Loja Centro" : "Loja Bairro Novo",
  valor: i === 0 ? 1234567.89 : 25.5 + i * 3.1,
  dia: DIAS[Math.min(DIAS.length - 1, Math.floor(i / 24))],
  situacao: SITUACOES[i % SITUACOES.length],
}));

export type Cliente = { id: string; nome: string; cidade: string };

// carteira grande: começos com acento, minúscula e número (vão para «#»); não há ninguém em K, Q, U, W, X e Y
const COMECOS = ["Álvaro", "Ana", "Bazar", "Casa", "Distribuidora", "Érica", "Farmácia", "Gráfica", "Hotel", "Império", "João", "Lanchonete", "Mercado", "Mercearia", "Nova", "ótica", "Padaria", "Restaurante", "Supermercado", "Tabacaria", "Vidraçaria", "Zé", "3 Irmãos"];
const FINS = ["Aurora", "Boa Vista", "Central", "do Porto", "Esperança", "Primavera", "Santa Luzia", "São Jorge"];
const CIDADES = ["Recife", "Olinda", "Caruaru", "Petrolina"];

export const CARTEIRA: Cliente[] = Array.from({ length: 5000 }, (_, i) => ({
  id: `p${i + 1}`,
  nome: `${COMECOS[i % COMECOS.length]} ${FINS[i % FINS.length]} ${String(i + 1).padStart(4, "0")}`,
  cidade: CIDADES[i % CIDADES.length],
}));
