// Sair do aparelho (vendas-campo.md §9): sair apaga tudo o que o campo guardou. O que o vendedor ainda não enviou se perderia junto,
// então quem sai é avisado antes e confirma; nada é apagado em silêncio.
import { plural } from "../format";
import { contarNaoEnviados } from "./armazem";

const comNumero = (n: number, um: string, varios: string) => `${n} ${plural(n, um, varios)}`;

/** O que dizer antes de sair, ou null se não há nada não enviado neste aparelho. */
export async function avisoDeSaida(): Promise<string | null> {
  const { pedidos, clientes } = await contarNaoEnviados();
  if (!pedidos && !clientes) return null;
  const partes = [pedidos ? comNumero(pedidos, "pedido não enviado", "pedidos não enviados") : "", clientes ? comNumero(clientes, "cadastro de cliente não enviado", "cadastros de cliente não enviados") : ""].filter(Boolean);
  return `${partes.join(" e ")} ${pedidos + clientes === 1 ? "será apagado" : "serão apagados"} deste aparelho e não dá para recuperar. Envie antes de sair, ou saia assim mesmo.`;
}
