// SELETOR-63: o quadradinho da loja, o mesmo no topo, na faixa e na gaveta. Sem logomarca enviada, a marca desenhada aqui (a inicial
// sobre uma cor) vale só na tela: nada é salvo, e ela some assim que a loja envia a sua.
import "./lojas.css";
import { useLogoDaLoja } from "../lib/logo";
import { corDaLoja, inicialDaLoja } from "./loja-marca-regras";

/** Reabrir a faixa não pede de novo a logomarca de cada loja. */
const VALE = 30 * 60_000;

export function MarcaLoja({ loja, alt = "" }: { loja: { id: string; nome: string; ordem?: number } | undefined; alt?: string }) {
  // erro-silencioso: a logomarca aqui é enfeite; sem resposta vale a marca desenhada, e a tela de envio é quem mostra o erro
  const { data, isLoading } = useLogoDaLoja(loja?.id, VALE);
  if (data?.imagem) return <span className="mlj logo"><img src={data.imagem} alt={alt} /></span>;
  // enquanto a resposta não vem, o lugar fica guardado: a letra piscando antes da logomarca seria uma troca de marca
  if (!loja || isLoading) return <span className="mlj vazia" aria-hidden="true" />;
  return <span className={`mlj c${corDaLoja(loja)}`} aria-hidden="true">{inicialDaLoja(loja.nome)}</span>;
}
