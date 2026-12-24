// conversas-57 (L6): «Ler pedido» a partir de um arquivo da conversa. É o mesmo fluxo do Assistente: a leitura é um rascunho, a pessoa
// confere e só «Adicionar» grava, no pedido vivo dela, com o cliente da conversa.
import "../assistente-ia/conversa/conversa.css";
import { ArrowRight } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { lerArquivoDoPedido, refrescaTelasDoPedido } from "../assistente-ia/conversa/lerArquivo";
import LerPedido from "../assistente-ia/conversa/LerPedido";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { Modal, Spinner } from "../ui/ui";
import { baixarDaConversa } from "./ConversasArquivo";

type Props = { conversa: string; mensagem: string; mime: string; clienteId: string | null; onFechar: () => void };

export default function ConversasLerPedido({ conversa, mensagem, mime, clienteId, onFechar }: Props) {
  const qc = useQueryClient();
  const nav = useNavigate();
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  const [feito, setFeito] = useState<Schemas["ComandoOutput"] | null>(null);
  // a leitura custa IA: uma por abertura, sem repetir sozinha
  const leitura = useQuery({
    queryKey: ["conversa-ler-pedido", mensagem],
    queryFn: async () => lerArquivoDoPedido(await baixarDaConversa(conversa, mensagem, mime)),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  async function aplicar(linhas: Schemas["AplicarLinha"][]) {
    if (ocupado) return;
    setOcupado(true);
    setErro("");
    try {
      const r = await api.call(api.client.POST("/ia/pedido-vivo/ler-arquivo/aplicar", { body: { linhas, cliente_id: clienteId ?? undefined } }));
      setFeito(r);
      refrescaTelasDoPedido(qc);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível adicionar ao pedido."));
    } finally {
      setOcupado(false);
    }
  }
  const link = feito?.pedido?.pedido_id ? feito.pedido.link : "";
  return (
    <Modal open onClose={onFechar} title="Ler pedido">
      <div className="cv-rascunho" data-testid="conversa-ler-modal">
        {!clienteId && !feito && <p className="cv-aviso">Este número não é de um cliente cadastrado: as linhas ficam anotadas no Assistente até você dizer o cliente.</p>}
        {leitura.isPending && <Spinner label="Lendo o arquivo" />}
        {leitura.isError && <div className="alert" role="alert">{msgErro(leitura.error, "Não foi possível ler o arquivo.")}</div>}
        {leitura.data && !feito && <LerPedido dados={leitura.data} fechada={null} ocupado={ocupado} aoAplicar={(l) => void aplicar(l)} aoDescartar={onFechar} />}
        {erro && <div className="alert" role="alert" data-testid="conversa-ler-erro">{erro}</div>}
        {feito && (
          <>
            <p role="status" data-testid="conversa-ler-feito">{feito.mensagem}</p>
            <div className="cv-acts">
              {link && <button type="button" className="btn primary" onClick={() => void nav({ to: link } as never)} data-testid="conversa-abrir-orcamento">Abrir o orçamento <ArrowRight size={15} /></button>}
              <button type="button" className="btn ghost" onClick={onFechar}>Fechar</button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
