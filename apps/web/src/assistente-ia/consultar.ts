import { api } from "../lib/session";

// Chamada JSON à API para as telas de IA e de perfil de acesso (erro com o motivo do servidor): uma só para a aba IA e para «Minha conta › IA».
export async function consultar<T>(rota: string, metodo = "GET", dados?: unknown): Promise<T> {
  const resposta = await api.fetch(new Request("/v1" + rota, dados === undefined && metodo === "GET" ? {} : {
    method: metodo, headers: { "Content-Type": "application/json" }, body: JSON.stringify(dados ?? {}),
  }));
  if (!resposta.ok) {
    // melhor-esforço: o motivo vem do corpo do erro; sem corpo legível vale a frase padrão logo abaixo
    const corpo = await resposta.json().catch(() => null) as { detail?: string } | null;
    throw new Error(corpo?.detail || (resposta.status === 409 ? "O rascunho foi alterado. Recarregue para revisar." : "Não foi possível acessar o perfil de IA."));
  }
  return resposta.json();
}
