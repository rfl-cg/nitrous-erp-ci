import { reduzMovimento } from "../lib/midia";
import { useEffect, useRef, type ButtonHTMLAttributes, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { X } from '@phosphor-icons/react';
import { useModoUI } from '../shell/modo-ui';
import { useLayer } from './layers';
import './sheet.css';
import { emCss } from "../lib/tamanho-tela";

export type SheetProps = { open: boolean; onClose: () => void; title: string; children: ReactNode; footer?: ReactNode; wide?: boolean;
  /** Toque: sem cabeçalho nem corpo próprios; o conteúdo traz os seus (Drawer das telas). */
  bare?: boolean;
  /** Toque: classe a mais na folha. */
  classe?: string;
  /** Toque: outro gesto para a alça, no lugar do padrão (a `Folha` do celular: segue o dedo e mede a velocidade). */
  alca?: Pick<ButtonHTMLAttributes<HTMLButtonElement>, 'onPointerDown' | 'onPointerMove' | 'onPointerUp' | 'onPointerCancel'> };

/** Devolve à página o nó que o React acabou de remover, inerte e invisível para leitores e testes, só para a animação de saída. */
function saida(el: HTMLElement) {
  if (el.isConnected) return;
  // a cópia não pode ser achada por rótulo, texto de ajuda nem id (leitores e testes veem só a janela nova)
  const ATRS = ['id', 'data-testid', 'aria-label', 'aria-labelledby', 'aria-describedby', 'placeholder', 'title', 'name', 'for', 'role'];
  [el, ...el.querySelectorAll(ATRS.map(a => `[${a}]`).join(','))].forEach(n => ATRS.forEach(a => n.removeAttribute(a)));
  el.querySelectorAll('label').forEach(n => n.replaceWith(...Array.from(n.childNodes)));
  el.classList.replace('sheet-overlay', 'sheet-fora');
  el.classList.add('saindo');
  el.setAttribute('aria-hidden', 'true');
  el.inert = true;
  document.body.append(el);
  setTimeout(() => el.remove(), 240);
}

/** Folha no toque; mantém o modal aprovado no computador. */
export function Sheet({ open, onClose, title, children, footer, wide, bare, classe, alca }: SheetProps) {
  const touch = useModoUI() !== 'desktop';
  const ref = useRef<HTMLDivElement>(null);
  const drag = useRef<number | null>(null);
  const volta = useRef<number>(0); // o fim da transição da última soltura antes do limite
  useLayer(open, ref, onClose, true, touch);
  // O teclado virtual encolhe a área visível: a folha acompanha, para o rodapé não ficar atrás dele.
  useEffect(() => {
    const vv = window.visualViewport;
    const el = ref.current;
    if (!open || !touch || !vv || !el) return;
    const ajusta = () => {
      el.style.setProperty('--vv-h', `${emCss(vv.height)}px`);
      el.style.setProperty('--vv-top', `${emCss(vv.offsetTop)}px`);
    };
    ajusta();
    vv.addEventListener('resize', ajusta);
    vv.addEventListener('scroll', ajusta);
    return () => { vv.removeEventListener('resize', ajusta); vv.removeEventListener('scroll', ajusta); };
  }, [open, touch]);
  // Saída: o React tira a camada na hora (foco, teclado e estado seguem iguais); a cópia desligada só anima e some.
  useEffect(() => {
    const el = ref.current;
    if (!open || !el) return;
    return () => saida(el);
  }, [open]);
  if (!open) return null;
  return createPortal(<div ref={ref} className={`modal-overlay ${touch ? 'sheet-overlay' : ''}`} onClick={touch ? e => e.stopPropagation() : undefined} onPointerDown={e => { if (e.target === e.currentTarget) onClose(); }}>
    <div className={`modal ${wide ? 'wide' : ''} ${touch ? `sheet ${classe ?? ''}` : ''}`} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1}>
      {touch && <button type="button" className="sheet-grab" aria-label="Arrastar para fechar" onPointerDown={e => { e.currentTarget.parentElement!.style.transition = ""; drag.current = e.clientY; e.currentTarget.setPointerCapture(e.pointerId); }} onPointerMove={e => {
        if (drag.current !== null) e.currentTarget.parentElement!.style.transform = `translateY(${emCss(Math.max(0, e.clientY - drag.current))}px)`;
      }} onPointerCancel={e => { drag.current = null; e.currentTarget.parentElement!.style.transform = ''; }} onPointerUp={e => {
        const delta = drag.current === null ? 0 : e.clientY - drag.current;
        drag.current = null;
        const folha = e.currentTarget.parentElement!;
        if (delta > 80) { folha.style.transform = ''; onClose(); return; }
        // Soltou antes do limite: a folha volta ao lugar com transição (só transform). Com menos movimento pedido volta de uma vez,
        // e a transição que uma soltura anterior deixou (ela só sai 200 ms depois) não pode valer para esta.
        clearTimeout(volta.current);
        if (delta > 0 && !reduzMovimento()) {
          folha.style.transition = 'transform 180ms var(--ease)';
          volta.current = window.setTimeout(() => { folha.style.transition = ''; }, 200);
        } else folha.style.transition = '';
        folha.style.transform = '';
      }} {...alca} onClick={e => { if (e.detail === 0) onClose(); }}><span /></button>}
      {touch && bare ? children : <>
        <header><h2>{title}</h2><button className="icon-btn" onClick={onClose} aria-label="Fechar"><X className="ic" /></button></header>
        <div className="modal-body">{children}</div>
        {footer && <footer>{footer}</footer>}
      </>}
    </div>
  </div>, document.body);
}
