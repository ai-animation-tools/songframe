import type { ShotProduction } from '@shared/types';
import { isVideoPath } from '../../components/shotState';

/** Метка версии картинки карточки: у картинки принятого комплекта — её sha256, у опор и скачанных изображений попытки нет. */
export function shotImageVersion(shot: ShotProduction): string | null {
  return shot.asset?.frame ? (shot.asset.frameVersion ?? null) : null;
}

/**
 * Изображение карточки плана: первая опора из папки принятого комплекта (без опор — кадр его видео), без комплекта — первая опора последней
 * попытки с опорами, иначе скачанное изображение. Видео карточка не показывает: десятки видео в сетке держат по
 * декодеру на каждое и вешают страницу. Пакеты перечислены от старых к новым, поэтому берём последние материалы.
 */
export function shotImage(shot: ShotProduction): string | null {
  const packages = [...shot.packages].reverse();
  return (
    shot.asset?.frame ??
    packages.flatMap((pkg) => pkg.keyframes.map((frame) => frame.imagePath)).find((path): path is string => !!path) ??
    packages.flatMap((pkg) => pkg.request?.downloads ?? []).find((path) => !isVideoPath(path)) ??
    null
  );
}
