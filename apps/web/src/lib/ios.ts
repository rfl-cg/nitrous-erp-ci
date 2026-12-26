/** iPhone e iPad (o iPad recente se apresenta como Mac com toque). */
export const ehIOS = () => typeof navigator !== "undefined" && (/iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1));
