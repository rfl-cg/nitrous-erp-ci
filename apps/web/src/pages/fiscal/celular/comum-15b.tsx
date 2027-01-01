// Peças comuns das vistas de celular do pacote CEL-15B.
import { useRef } from "react";
import { useLayer } from "../../../ui/layers";
import { useSegurarVoltar } from "../../../ui/celular/useSegurarVoltar";
import { SemConexao } from "../../../ui/celular/Estados";
import { Button } from "../../../ui/ui";

/**
 * Registra a camada (`useLayer`) de uma tela de detalhe sobreposta em um componente filho montado ANTES das folhas.
 * Assim, mesmo quando toda a vista remonta (rotação / troca de largura), a camada do detalhe entra no histórico
 * abaixo das folhas filhas e o Voltar/Esc fecha sempre a folha primeiro e só depois o detalhe.
 */
export function CamadaDetalhe({ aberta, aoFechar }: { aberta: boolean; aoFechar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayer(aberta, ref, aoFechar, false, true);
  return <span ref={ref} hidden />;
}

/** Estado offline padronizado com ação para tentar novamente. */
export function EstadoSemConexao15B({ detalhe, aoTentar }: { detalhe?: string; aoTentar: () => void }) {
  return (
    <div className="f15b-grupo">
      <SemConexao detalhe={detalhe} />
      <div className="f15b-acoes">
        <Button type="button" className="cel-bt primary" onClick={aoTentar}>
          Tentar novamente
        </Button>
      </div>
    </div>
  );
}

/**
 * Dentro da folha de um envio à SEFAZ, à Sefin ou por e-mail: enquanto o pedido não responde, «voltar» e Esc não fecham
 * (`useSegurarVoltar`) e a folha diz o motivo. Quem usa também ignora o `onFechar` e desabilita o botão de fechar.
 */
export function TravaDeEnvio({ enviando }: { enviando: boolean }) {
  const ref = useSegurarVoltar(enviando);
  return (
    <>
      <span ref={ref} hidden />
      {enviando && <p className="f15b-mudo" role="status">Envio em andamento. Aguarde a resposta para fechar esta janela.</p>}
    </>
  );
}
