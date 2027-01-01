import { useNavigate, useRouter } from "@tanstack/react-router";

/**
 * O «voltar» de uma tela do celular: volta à entrada anterior do app, sem empilhar outra (senão o voltar seguinte retorna à tela
 * de onde a pessoa acabou de sair). Aberta direto pelo endereço, não há entrada anterior: vai a `destino` no lugar dela.
 */
export function useVoltarOu(destino: string | { to: string; search?: Record<string, string> }) {
  const router = useRouter();
  const nav = useNavigate();
  return () => (router.history.canGoBack() ? router.history.back() : void nav({ ...(typeof destino === "string" ? { to: destino } : destino), replace: true } as never));
}
