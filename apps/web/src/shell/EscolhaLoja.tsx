// TROCA-LOJA-63: a única janela sobre a loja da tela. Duas perguntas: antes de trocar com algo digitado, e quando o servidor recusa uma
// gravação porque a sessão já está em outra loja (nada foi gravado e nada do digitado se perde). Carregada só quando há o que perguntar.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { adotarLoja, lojaDoToken, type Escolha, type PedidoLoja } from "../lib/loja-da-tela";
import { msgErroLocal } from "../lib/erro";
import { api, session } from "../lib/session";
import { historicoAssentado } from "../ui/layers";
import { Modal, useToast } from "../ui/ui";
import { recarregarLoja } from "./troca";
import "./escolha-loja.css";

/** «na loja Centro», «na Filial Sul»: o nome que já diz o que é não repete a palavra. */
const comPalavra = (nome: string, palavra: "loja" | "empresa") => (/^(loja|filial|matriz|empresa)\b/i.test(nome) ? nome : nome ? `${palavra} ${nome}` : "");

type Recusa = Extract<PedidoLoja, { tipo: "recusa" }>;
type Troca = Extract<PedidoLoja, { tipo: "troca" }>;

export default function EscolhaLoja({ pedido }: { pedido: PedidoLoja }) {
  return pedido.tipo === "troca" ? <DaTroca pedido={pedido} /> : <DaRecusa pedido={pedido} />;
}

/** A janela (e a entrada dela no histórico, no toque) sai antes de a resposta chegar a quem perguntou. */
function useFechar() {
  const [aberta, setAberta] = useState(true);
  return {
    aberta,
    fechar: async (depois: () => void) => {
      setAberta(false);
      await new Promise((ok) => setTimeout(ok, 0));
      await historicoAssentado();
      depois();
    },
  };
}

function DaTroca({ pedido }: { pedido: Troca }) {
  const { aberta, fechar } = useFechar();
  const responder = (e: Escolha) => void fechar(() => pedido.resolver(e));
  const palavra = pedido.alvo;
  const de = comPalavra(pedido.atualNome, palavra) || `${palavra} atual`;
  const para = comPalavra(pedido.novoNome, palavra);
  return (
    <Modal open={aberta} onClose={() => responder("ficar")} title={`Trocar de ${palavra}?`}>
      <div className="escolha-loja" data-testid="escolha-loja">
        <p>Você preencheu esta tela na {de} e ainda não salvou.</p>
        <button type="button" className="btn primary" autoFocus onClick={() => responder("ficar")}>Continuar na {de}</button>
        {pedido.levar && <button type="button" className="btn" onClick={() => responder("levar")}>Trocar e levar para a {para}</button>}
        <button type="button" className="btn ghost danger" onClick={() => responder("descartar")}>Trocar e descartar</button>
      </div>
    </Modal>
  );
}

function DaRecusa({ pedido }: { pedido: Recusa }) {
  const { aberta, fechar } = useFechar();
  const toast = useToast();
  const qc = useQueryClient();
  const [ocupado, setOcupado] = useState(false);
  const { tela } = pedido;
  // a sessão atual (já é a outra loja): os nomes saem dela, sem mexer no que as telas têm em memória
  const agora = useQuery({ queryKey: ["escolha-loja", tela.id], queryFn: () => api.call(api.client.GET("/auth/me")), gcTime: 0, retry: 1 });
  const me = agora.data;
  const atual = lojaDoToken(session.token);
  const outraEmpresa = !!me && !me.lojas.some((l) => l.id === tela.id);
  const nomeTela = me?.lojas.find((l) => l.id === tela.id)?.nome ?? tela.nome;
  const de = outraEmpresa ? comPalavra(tela.empresaNome, "empresa") || "empresa da tela" : comPalavra(nomeTela, "loja") || "loja da tela";
  const para = outraEmpresa ? comPalavra(me.empresa, "empresa") : comPalavra(me?.lojas.find((l) => l.id === atual.loja)?.nome ?? "", "loja") || "outra loja";

  const cancelar = () => { if (!ocupado) void fechar(() => pedido.resolver(null)); };
  const voltar = async () => {
    setOcupado(true);
    try {
      if (outraEmpresa) await session.trocarEmpresa(tela.empresa);
      if (!(await session.trocarLoja(tela.id))) throw new Error("Não foi possível voltar para a loja desta tela.");
    } catch (e) {
      setOcupado(false);
      toast(msgErroLocal(e, "Não foi possível voltar para a loja desta tela."), "erro");
      return;
    }
    await fechar(() => { pedido.resolver(tela.id); void recarregarLoja(qc); });
  };
  const gravarNaAtual = () => void fechar(() => {
    adotarLoja(atual.loja, me, session.token);
    pedido.resolver(atual.loja);
    void recarregarLoja(qc);
  });

  return (
    <Modal open={aberta} onClose={cancelar} title={outraEmpresa ? "A empresa mudou" : "A loja mudou"}>
      <div className="escolha-loja" data-testid="loja-mudou">
        {!me && !agora.isError ? <p role="status">Conferindo em que loja você está…</p> : <>
          <p>Esta tela foi aberta na {de}, mas agora você está na {para} (a troca pode ter sido feita em outra aba). <b>Nada foi gravado</b> e o que você digitou continua aqui.</p>
          {(!outraEmpresa || tela.empresa) && <button type="button" className="btn primary" autoFocus disabled={ocupado} onClick={() => void voltar()}>Voltar para a {de} e gravar</button>}
          {!outraEmpresa && pedido.levar && atual.loja && me && <button type="button" className="btn" disabled={ocupado} onClick={gravarNaAtual}>Gravar na {para}</button>}
        </>}
        <button type="button" className="btn ghost" disabled={ocupado} onClick={cancelar}>Cancelar</button>
      </div>
    </Modal>
  );
}
