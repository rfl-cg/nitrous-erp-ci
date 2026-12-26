// Telegram (CON-11): conectar a pessoa, espelho do sino por categoria e configuração da empresa.
import { api, comRenovacao } from "./session";

export const telegram = {
  estado: () => comRenovacao(() => api.call(api.client.GET("/telegram"))),
  conectar: () => comRenovacao(() => api.call(api.client.POST("/telegram/conectar"))),
  desconectar: () => comRenovacao(() => api.call(api.client.POST("/telegram/desconectar"))),
  preferencias: (espelhar: boolean, categorias: { categoria: string; ativo: boolean }[]) =>
    comRenovacao(() => api.call(api.client.PUT("/telegram/preferencias", { body: { espelhar, categorias: categorias as never } }))),
  empresa: () => comRenovacao(() => api.call(api.client.GET("/telegram/empresa"))),
  salvarEmpresa: (modo: "plataforma" | "proprio", ativo: boolean, token?: string) =>
    comRenovacao(() => api.call(api.client.PUT("/telegram/empresa", { body: { modo, ativo, token: token || undefined } }))),
  verificar: () => comRenovacao(() => api.call(api.client.POST("/telegram/empresa/verificar"))),
};
