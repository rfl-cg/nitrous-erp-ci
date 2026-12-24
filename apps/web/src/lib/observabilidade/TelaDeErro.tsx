import { ArrowClockwise, House, Warning, ChatCenteredDots } from "@phosphor-icons/react";
import { Link, type ErrorComponentProps } from "@tanstack/react-router";
import { useContext, useEffect, useState } from "react";
import { CodigoDoErro } from "../../ui/CodigoDoErro";
import { registrarErroDaTela } from "./iniciar";
import { AbrirRelato, codigoDoEvento, useRelatosDisponiveis } from "./relato-contexto";
import "./relato.css";

export default function TelaDeErro({ error }: ErrorComponentProps) {
  const disponivel = useRelatosDisponiveis();
  const abrir = useContext(AbrirRelato);
  const [evento, setEvento] = useState<{ erro: unknown; id?: string }>();
  useEffect(() => {
    if (disponivel) setEvento({ erro: error, id: registrarErroDaTela(error) });
  }, [disponivel, error]);
  const id = evento?.erro === error ? evento?.id : undefined;
  return (
    <div className="erro-tela">
      <section className="erro-cartao" role="alert">
        <span className="erro-icone"><Warning size={26} aria-hidden /></span>
        <h2>Esta tela encontrou um erro</h2>
        <p>{id ? "O erro já foi registrado automaticamente e entra na fila de correção. " : ""}Recarregue a tela para continuar de onde parou.</p>
        {id && <div className="erro-codigo"><CodigoDoErro codigo={codigoDoEvento("E", id)} rotulo="Código do erro" /></div>}
        <div className="erro-acoes">
          <button className="btn primary" onClick={() => window.location.reload()}><ArrowClockwise className="ic" />Recarregar a tela</button>
          {disponivel && abrir && id && <button className="btn" onClick={() => abrir(id)}><ChatCenteredDots className="ic" />Contar o que aconteceu</button>}
        </div>
        <Link className="erro-inicio" to="/" reloadDocument><House className="ic" />Voltar ao início</Link>
      </section>
    </div>
  );
}
