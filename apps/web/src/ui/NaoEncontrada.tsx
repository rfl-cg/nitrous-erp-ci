// UX-31: endereço que não existe (link de e-mail antigo, favorito de tela que mudou, erro de digitação). Em vez do «Not Found» cru do
// roteador, mostra uma tela com saída (início e voltar). Dentro da casca o dock e o topo ficam; no Modo vendedor (/campo) vai sem dock.
// Só se chega aqui com sessão: as duas rotas `$` ficam atrás da guarda da casca e da guarda do campo (sem sessão, vai para o login).
// Não registra nada no Sentry: um erro por endereço digitado errado viraria uma fila de incidentes iguais.
// Carregada por `lazyRouteComponent`: chunk próprio, fora do JS inicial.
import { MagnifyingGlass } from "@phosphor-icons/react";
import { Link, useCanGoBack, useRouter } from "@tanstack/react-router";
import { Empty } from "./ui";
import "./nao-encontrada.css";

function Tela({ semCasca }: { semCasca: boolean }) {
  const router = useRouter();
  const podeVoltar = useCanGoBack();
  return (
    <div className={`nao-encontrada${semCasca ? " sem-casca" : ""}`} data-testid="nao-encontrada">
      <Empty
        heading
        icon={<MagnifyingGlass className="ic" />}
        title="Página não encontrada"
        text="O endereço pode ter sido alterado ou foi digitado incorretamente."
        action={
          <div className="nao-encontrada-acoes">
            <Link to="/" className="btn primary">Ir para o início</Link>
            <button type="button" className="btn" disabled={!podeVoltar} onClick={() => router.history.back()}>Voltar</button>
          </div>
        }
      />
    </div>
  );
}

export const NaoEncontradaNaCasca = () => <Tela semCasca={false} />;
export const NaoEncontradaSemCasca = () => <Tela semCasca />;
