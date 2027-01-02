import { ArrowRight, ChatCircle, Check, Envelope, PaperPlaneTilt, Plugs, ShoppingCart } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { telegram } from "../../lib/telegram";
import { api, useCan } from "../../lib/session";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Modal, Spinner } from "../../ui/ui";
import { CartaoCanal } from "../CanaisMensagem";
import { ConfigEmails } from "../ConfigEmails";
import { ConectarModal } from "../canais/Contas";
import { useContas } from "../canais/comum";
import { TelegramEmpresa } from "../TelegramEmpresa";
import { Corpo, Linha, PedirAdmin, Rodape, type Ctx } from "./comum";
import "./finais.css";

type Canal = "whatsapp" | "email" | "telegram" | "mercados";
type Janela = Canal | null;

/** 10 · Conectar: nada novo aqui; cada «Conectar» abre, numa janela, o mesmo formulário da tela do sistema. */
export function TelaConectar({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const podeCanais = can("config.canais"), podeEmail = can("config.email"), podeMercados = can("canais.configurar");
  const [janela, setJanela] = useState<Janela>(null);
  const [depois, setDepois] = useState<Canal[]>([]);
  const canais = useQuery({ queryKey: ["canais-mensagem"], enabled: podeCanais, queryFn: () => api.call(api.client.GET("/canais-mensagem")) });
  const emails = useQuery({ queryKey: ["config-emails"], enabled: podeEmail, queryFn: () => api.call(api.client.GET("/config/emails")) });
  const transporte = useQuery({ queryKey: ["config-emails-transporte"], enabled: podeEmail, queryFn: () => api.call(api.client.GET("/config/emails/transporte")) });
  const bot = useQuery({ queryKey: ["telegram-empresa"], enabled: podeCanais, queryFn: telegram.empresa, retry: false });
  const contas = useContas(podeMercados);

  const whats = canais.data?.find((c) => c.tipo === "whatsapp");
  const ligado: Record<Canal, boolean> = {
    whatsapp: !!whats?.ativo,
    email: emails.data?.modo === "proprio" || transporte.data?.transporte === "gmail" || transporte.data?.transporte === "outlook",
    telegram: !!bot.data?.ativo,
    mercados: !!contas.data?.some((c) => c.situacao !== "desconectada"),
  };
  const algum = Object.values(ligado).some(Boolean);

  const acao = (id: Canal, pode: boolean) => {
    if (!pode) return <PedirAdmin />;
    if (ligado[id]) return (
      <>
        <span className="cfg-tag ok"><Check className="ic" weight="bold" />Conectado</span>
        <button type="button" className="btn ghost sm" onClick={() => setJanela(id)} data-testid={`cfg-ajustar-${id}`}>Ajustar</button>
      </>
    );
    return (
      <>
        {depois.includes(id)
          ? <span className="cfg-tag mut">Deixar para depois</span>
          : <button type="button" className="btn ghost sm" onClick={() => setDepois((x) => [...x, id])} data-testid={`cfg-depois-${id}`}>Depois</button>}
        <button type="button" className="btn sm" onClick={() => setJanela(id)} data-testid={`cfg-conectar-${id}`}>Conectar</button>
      </>
    );
  };
  const fechar = () => {
    setJanela(null);
    void canais.refetch();
    void bot.refetch();
  };

  return (
    <section className="cfg-scr" data-s="conectar">
      <Corpo icone={<Plugs className="ic" />} titulo="Conectar seus canais" lead="Para enviar pedidos, cobranças e avisos pelos canais que você já usa com os clientes.">
        <ErroApoio consultas={[[canais, "o WhatsApp"], [emails, "o e-mail"], [transporte, "o e-mail"], [bot, "o Telegram"], [contas, "os marketplaces"]]} />
        <ul className="cfg-stl" data-testid="cfg-canais">
          <Linha id="whatsapp" icone={<ChatCircle className="ic" />} titulo="WhatsApp da loja" sub="Envia pedidos, boletos e lembretes">{acao("whatsapp", podeCanais)}</Linha>
          <Linha id="email" icone={<Envelope className="ic" />} titulo="E-mail da loja" sub="Os e-mails são enviados do seu endereço">{acao("email", podeEmail)}</Linha>
          <Linha id="telegram" icone={<PaperPlaneTilt className="ic" />} titulo="Telegram" sub="Avisos para você e a equipe">{acao("telegram", podeCanais)}</Linha>
          <Linha id="mercados" icone={<ShoppingCart className="ic" />} titulo="Marketplaces e loja virtual" sub="Mercado Livre, Shopee, Nuvemshop">{acao("mercados", podeMercados)}</Linha>
        </ul>

        <Modal open={janela === "whatsapp"} onClose={fechar} title="WhatsApp da loja" wide>
          <div className="canais-pg cfg-janela">
            {estadoDaLista(canais, false) === "erro" ? <ErroCarregar q={canais} oque="os canais" /> : whats ? <CartaoCanal key={whats.atualizado_em} canal={whats} podeEditar={podeCanais} /> : <Spinner />}
          </div>
        </Modal>
        <Modal open={janela === "email"} onClose={fechar} title="E-mail da loja" wide>
          <div className="cfg-janela"><ConfigEmails semCabecalho /></div>
        </Modal>
        <Modal open={janela === "telegram"} onClose={fechar} title="Telegram">
          <div className="canais-pg cfg-janela"><TelegramEmpresa podeEditar={podeCanais} /></div>
        </Modal>
        {podeMercados && <ConectarModal aberto={janela === "mercados"} onClose={fechar} />}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(undefined, algum ? "feito" : "pulado")} data-testid="cfg-continuar">Continuar<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
