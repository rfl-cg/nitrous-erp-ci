// Sair do aparelho (vendas-campo.md §9): sair apaga tudo o que o campo guardou. O que o vendedor ainda não enviou se perderia junto,
// então quem sai é avisado antes e confirma; nada é apagado em silêncio.
import { plural } from "../format";
import { contarNaoEnviados } from "./armazem";

const comNumero = (n: number, um: string, varios: string) => `${n} ${plural(n, um, varios)}`;

/** O que dizer antes de sair, ou null se não há nada não enviado neste aparelho. */
export async function avisoDeSaida(ficam = false): Promise<string | null> {
  const { pedidos, clientes } = await contarNaoEnviados();
  if (!pedidos && !clientes) return null;
  const partes = [pedidos ? comNumero(pedidos, "pedido não enviado", "pedidos não enviados") : "", clientes ? comNumero(clientes, "cadastro de cliente não enviado", "cadastros de cliente não enviados") : ""].filter(Boolean);
  // sessão recusada (Modo vendedor): sair não apaga o que não subiu
  if (ficam) return `${partes.join(" e ")} ${pedidos + clientes === 1 ? "fica" : "ficam"} neste aparelho. Quando o mesmo usuário entrar, o envio continua; o que o sistema não aceitar volta para conferência.`;
  return `${partes.join(" e ")} ${pedidos + clientes === 1 ? "será excluído" : "serão excluídos"} deste aparelho e não será possível recuperar. Envie antes de sair ou saia mesmo assim.`;
}

/** ROB-103: o aviso de quem saiu e deixou dados no aparelho (`logout()` devolveu `aparelhoLimpo: false`, via `avisarSeAparelhoSujo`); a saída continua. */
const AVISO_APARELHO_NAO_LIMPO = "A sessão foi encerrada, mas nem todos os dados foram excluídos deste aparelho. Feche as outras abas do Nitrous e limpe os dados do site no navegador.";
/** ROB-103: o que as telas de saída fazem com o resultado do `logout()`: só avisa na falha; a navegação para `/login` é de quem chama. */
export const avisarSeAparelhoSujo = (saida: { aparelhoLimpo: boolean }, toast: (msg: string, tipo: "erro") => void) => {
  if (!saida.aparelhoLimpo) toast(AVISO_APARELHO_NAO_LIMPO, "erro");
};
