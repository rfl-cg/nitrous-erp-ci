import { createContext, useSyncExternalStore } from "react";
import { observarRelatos, relatosDisponiveis } from "./iniciar";

export const AbrirRelato = createContext<((erroId?: string) => void) | undefined>(undefined);
export const useRelatosDisponiveis = () => useSyncExternalStore(observarRelatos, relatosDisponiveis);

export const codigoDoEvento = (prefixo: "E" | "R", id: string) =>
  prefixo + "-" + id.slice(0, 6).toUpperCase();
