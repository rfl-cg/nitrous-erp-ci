// conversas-57 (L6): «Ler pedido» a partir de um arquivo da conversa. É o mesmo fluxo do Assistente: a leitura é um rascunho, a pessoa
// confere e só «Adicionar» grava, no pedido vivo dela. O cliente é o da conversa, decidido pelo servidor.
import "../assistente-ia/conversa/conversa.css";
import { ArrowRight } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { lerArquivoDoPedido, refrescaTelasDoPedido } from "../assistente-ia/conversa/lerArquivo";
import LerPedido from "../assistente-ia/conversa/LerPedido";
import { abrirAssistente } from "../assistente-ia/eventos";
import { ehStatus, msgErro } from "../lib/erro";
import { api, useCan } from "../lib/session";
import { Modal, Spinner } from "../ui/ui";
import { baixarDaConversa } from "./ConversasArquivo";

type Props = { conversa: string; mensagem: string; mime: string; semCliente: boolean; onFechar: () => void };

export default function ConversasLerPedido({ conversa, mensagem, mime, semCliente, onFechar }: Props) {
  const can = useCan();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [ocupado, setOcupado] = useState(false);
  const [erro, setErro] = useState("");
  const [recusado, setRecusado] = useState(false); // há outro pedido em andamento: a tela mostra por onde sair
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
    setRecusado(false);
    try {
      const r = await api.call(api.client.POST("/ia/pedido-vivo/ler-arquivo/aplicar", { body: { linhas, conversa_id: conversa, mensagem_id: mensagem } }));
      setFeito(r);
      refrescaTelasDoPedido(qc);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível adicionar ao pedido."));
      setRecusado(ehStatus(e, 409));
    } finally {
      setOcupado(false);
    }
  }
  const link = feito?.pedido?.pedido_id ? feito.pedido.link : "";
  return (
    <Modal open onClose={onFechar} title="Ler pedido">
      <div className="cv-rascunho" data-testid="conversa-ler-modal">
        {semCliente && !feito && <p className="cv-aviso">Esta conversa não está vinculada a um cliente. Se um único cliente ativo tiver este número, as linhas são lançadas para ele. Caso contrário, só são lançadas se não houver outro pedido em andamento, e ficam anotadas no Assistente até você informar o cliente.</p>}
        {leitura.isPending && <Spinner label="Lendo o arquivo" />}
        {leitura.isError && <div className="alert" role="alert">{msgErro(leitura.error, "Não foi possível ler o arquivo.")}</div>}
        {leitura.data && !feito && <LerPedido dados={leitura.data} fechada={null} ocupado={ocupado} aoAplicar={(l) => void aplicar(l)} aoDescartar={onFechar} />}
        {erro && <div className="alert" role="alert" data-testid="conversa-ler-erro">{erro}</div>}
        {recusado && (
          <div className="cv-acts" data-testid="conversa-ler-saida">
            {can("ia.usar") && <button type="button" className="btn" onClick={() => { onFechar(); abrirAssistente(); }}>Abrir o Assistente</button>}
            <button type="button" className="btn" onClick={() => void nav({ to: "/orcamentos/novo" } as never)}>Novo orçamento</button>
            {semCliente && can("cadastros.clientes.criar") && <button type="button" className="btn ghost" onClick={() => void nav({ to: "/cadastros/clientes/novo" } as never)}>Cadastrar o cliente</button>}
          </div>
        )}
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
