import { useQuery } from "@tanstack/react-query";
import { api } from "./session";

// CON-08 / CRM-G14: estado da conta de calendário da pessoa logada (Google OU Outlook; a mesma rota /google), usado pela Agenda (GoogleAgenda) e pelo agendamento de relatórios (planilha, só Google).
export type GoogleStatus = {
  conectado: boolean; disponivel: boolean; disponivel_microsoft: boolean; provedor: "google" | "microsoft" | ""; conta: string; estado: "desconectado" | "ativo" | "reconectar"; enviar_agenda: boolean; trazer_ocupado: boolean;
  eventos: number; ocupados: number; ultima_sync_em?: string | null; ultimo_erro: string; pode_agenda: boolean;
};
export const CHAVE_GOOGLE = ["agenda-google"];
export const useGoogleStatus = (ativo: boolean) =>
  useQuery({ queryKey: CHAVE_GOOGLE, enabled: ativo, staleTime: 30_000, queryFn: () => api.call(api.client.GET("/google")) as Promise<GoogleStatus> });
