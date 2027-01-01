// Tipos da tela «WhatsApp» do console (CD-36). O estado do número do Nitrous vem do iam (/plataforma/whatsapp).
import type { WhatsAppOperacao } from "../tipos";

export type Situacao = "conectado" | "desconectado" | "sem_informacao";

export type NumeroEmpresa = { empresa: string; situacao: Situacao; desde?: string; enviadas_hoje: number; falhas_hoje: number };

export type EnvioDia = { dia: string; entregues: number; sem_confirmacao: number; falhas: number };

export type Pausa = { pausado: boolean; versao: number; desde?: string };

export type WhatsAppNumeros = {
  empresas: NumeroEmpresa[];
  enviadas_hoje: number;
  falhas_hoje: number;
  na_fila: number;
  dias: EnvioDia[];
  envio_real: boolean;
  limites: { por_minuto: number; por_dia: number; por_contato_dia: number; teto_numeros: number };
  pausa: Pausa;
};

export type NumeroNitrous = { disponivel: boolean; provedor: string; situacao: "conectado" | "conectando" | "desconectado" | "ausente" | "indisponivel"; conectado: boolean };

export type Pareamento = { situacao: NumeroNitrous["situacao"]; imagem: string; codigo: string };

// WA-03: a transição traz o nome para exibir («Número do Nitrous» ou a empresa), nunca o nome da instância de uma empresa.
export type TransicaoNumero = { instancia: string; nome: string; de: string; para: string; em: string };
export type OperacaoWhatsApp = Omit<WhatsAppOperacao, "transicoes"> & { transicoes: TransicaoNumero[] };
