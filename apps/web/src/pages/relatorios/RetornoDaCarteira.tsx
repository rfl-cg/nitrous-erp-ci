// «Agendar retorno» da Carteira em risco. O botão fica em cada cliente e a janela é uma só, acima das duas vistas: girar o
// aparelho ou estreitar a janela troca a vista sem fechar o formulário nem apagar o que foi digitado.
import { PhoneCall } from "@phosphor-icons/react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { useCan } from "../../lib/session";
import { AgendarRetorno } from "../agenda/AgendarRetorno";

type Cliente = { id: string; nome: string };

const useRetorno = () => useEstadoDaTela<Cliente | null>("rel:carteira:retorno", null);

export function BotaoRetorno({ cliente, className }: { cliente: Cliente; className: string }) {
  const can = useCan();
  const [, abrir] = useRetorno();
  if (!can("agenda.editar")) return null;
  return (
    <button type="button" className={className} onClick={() => abrir(cliente)} data-testid="agendar-retorno">
      <PhoneCall className="ic" />Agendar retorno
    </button>
  );
}

export function JanelaDoRetorno() {
  const [cliente, abrir] = useRetorno();
  return <AgendarRetorno cliente={cliente ?? undefined} aberto={!!cliente} onFechar={() => abrir(null)} />;
}
