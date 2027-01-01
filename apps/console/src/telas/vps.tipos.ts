import type { Conteiner, VPS } from "../tipos";

export type Periodo = "24h" | "7d" | "90d";
export type EspacoServidor = {
  chave: "banco" | "arquivos" | "backups" | "demais";
  bytes?: number;
  estado: "medido" | "parcial" | "nao_configurado" | "indisponivel" | "externo";
  variavel?: string;
  motivo?: "sem_permissao" | "limite";
};
export type VPSDetalhada = Omit<VPS, "agora" | "conteineres"> & {
  agora: VPS["agora"] & { nucleos_pct: number[] };
  conteineres: (Conteiner & { ha?: string })[];
  conteineres_configurado: boolean;
  periodo: Periodo;
  historico: VPS["serie_24h"];
  pico_cpu?: { pct: number; em: string; por_hora: boolean };
  disco_90_em_dias?: number;
  espaco: EspacoServidor[];
};
