// TROCA-LOJA-63: a única janela sobre a loja da tela. Duas perguntas: antes de trocar com algo digitado, e quando o servidor recusa uma
// gravação porque a sessão já está em outra loja (nada foi gravado e nada do digitado se perde). Vai no pacote inicial de propósito:
// ela é pedida justamente quando há o que perder, e um pedaço que não chegasse levaria o app inteiro junto.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { adotarLoja, lojaDoToken, type Escolha, type PedidoLoja } from "../lib/loja-da-tela";
import { msgErroSimples, msgFixa, statusDe } from "../lib/erro";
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
  if (pedido.tipo === "salva") return <DaSalva pedido={pedido} />;
  return pedido.tipo === "troca" ? <DaTroca pedido={pedido} /> : <DaRecusa pedido={pedido} />;
}

function DaSalva({ pedido }: { pedido: Extract<PedidoLoja, { tipo: "salva" }> }) {
  const { aberta, fechar } = useFechar();
  const responder = (outro: boolean) => void fechar(() => pedido.resolver(outro));
  return (
    <Modal open={aberta} onClose={() => responder(false)} title="Operação já salva">
      <div className="escolha-loja" data-testid="ja-salva">
        <p>{pedido.detalhe}</p>
        <button type="button" className="btn primary" autoFocus onClick={() => responder(false)}>Manter apenas o registro salvo</button>
        <button type="button" className="btn" onClick={() => responder(true)}>Salvar outro registro</button>
      </div>
    </Modal>
  );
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
  // a loja da tela não está entre as da sessão: ou a pessoa está em outra empresa, ou a loja foi desativada (ou o acesso, tirado).
  // Sem a certeza de que a empresa é a mesma, vale «outra empresa», que nunca oferece gravar em outro lugar.
  const fora = !!me && !me.lojas.some((l) => l.id === tela.id);
  const sumiu = fora && !!tela.empresa && tela.empresa === atual.empresa;
  const outraEmpresa = fora && !sumiu;
  const nomeDaLoja = (id: string) => comPalavra(me?.lojas.find((l) => l.id === id)?.nome ?? "", "loja");
  const de = outraEmpresa
    ? comPalavra(tela.empresaNome, "empresa") || "empresa da tela"
    : nomeDaLoja(tela.id) || comPalavra(tela.nome, "loja") || "loja da tela";
  const para = outraEmpresa ? comPalavra(me!.empresa, "empresa") : nomeDaLoja(atual.loja) || "outra loja";
  // a gravação que já cita uma loja grava nela, seja qual for o botão: o rótulo diz essa loja, e não outra
  const nomeada = pedido.nomeadas.length === 1 ? pedido.nomeadas[0]! : "";
  const citaOutra = !!nomeada && nomeada !== tela.id;
  // há sempre volta para a loja da tela enquanto ela existe para a pessoa, mesmo que o pedido cite outra
  const podeVoltar = !sumiu && (!outraEmpresa || !!tela.empresa);
  // loja que sumiu: sem ter para onde voltar, a gravação na atual é a saída (menos no ajuste da própria loja que sumiu)
  const podeNaAtual = !!me && !!atual.loja && !outraEmpresa && (citaOutra || (!pedido.nomeadas.length && (pedido.levar || (sumiu && !pedido.ajuste))));
  const ondeGrava = citaOutra ? nomeDaLoja(nomeada) || "loja selecionada na tela" : para;
  // registro de uma loja que sumiu: salvar não o muda de loja, e o botão não diz o contrário
  const ficaNaSua = sumiu && !pedido.levar && !pedido.ajuste && !pedido.nomeadas.length;
  const verbo = pedido.grava ? "gravar" : "continuar";
  const acao = pedido.grava ? "Gravar" : "Continuar";
  const naOutra = ficaNaSua ? `${acao} e manter o registro na ${de}` : `${acao} na ${ondeGrava}`;

  const cancelar = () => { if (!ocupado) void fechar(() => pedido.resolver(null)); };
  const voltar = async () => {
    setOcupado(true);
    try {
      if (outraEmpresa) await session.trocarEmpresa(tela.empresa);
      if (!(await session.trocarLoja(tela.id))) throw new Error();
    } catch (e) {
      setOcupado(false);
      // queda ou servidor fora: o aviso de sempre diria que «pode não ter sido salvo», e aqui nada foi gravado
      const texto = "Não foi possível voltar para a loja desta tela. Nada foi gravado; tente novamente.";
      toast((statusDe(e) ?? 500) < 500 ? msgErroSimples(e, texto) : msgFixa(e, texto), "erro");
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
    <Modal open={aberta} onClose={cancelar} title={sumiu ? "Loja indisponível" : outraEmpresa ? "A empresa foi alterada" : "A loja foi alterada"}>
      <div className="escolha-loja" data-testid="loja-mudou">
        {!me && !agora.isError ? <p role="status">Verificando a loja atual…</p> : <>
          <p>
            {sumiu
              ? <>Esta tela foi aberta na {de}, que não está mais disponível para você (foi desativada ou o seu acesso foi alterado).</>
              : <>Esta tela foi aberta na {de}, mas agora você está na {para} (a troca pode ter sido feita em outra aba).</>}
            {" "}<b>Nada foi gravado</b> e o conteúdo digitado foi mantido.
          </p>
          {citaOutra && <p>A {pedido.grava ? "gravação" : "operação"} será feita na {nomeDaLoja(nomeada) || "outra loja"}, selecionada na tela.</p>}
          {ficaNaSua && <p>Este registro é da {de} e continua nela.</p>}
          {podeVoltar && <button type="button" className="btn primary" autoFocus disabled={ocupado} onClick={() => void voltar()}>Voltar para a {de} e {verbo}</button>}
          {podeNaAtual && <button type="button" className="btn" disabled={ocupado} onClick={gravarNaAtual}>{naOutra}</button>}
        </>}
        <button type="button" className="btn ghost" autoFocus={!!me && !podeVoltar} disabled={ocupado} onClick={cancelar}>Cancelar</button>
      </div>
    </Modal>
  );
}
