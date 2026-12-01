/**
 * 任务186/A97（6d P1-3②）：流光信标资源释放规则。
 *
 * 缺陷原貌：`playBeacon()` 结束时对 group 的每个子对象调 `geometry.dispose()`。
 * 但拖尾用的 `trailGeometry` 是**模块级共享**的一条胶囊几何——第一条信标播完
 * 就把它释放了，之后每一条流光都拿到已释放的几何（属性缓冲被清空），
 * 表现为「第一次有流光，第二次开始什么都没有」。
 *
 * 这里的规则：**只释放信标独享的材质；共享几何永远不在这里释放**，
 * 它们留给整场景 `dispose()` 统一处理。
 */

export interface Disposable {
  dispose: () => void
}

/** 一条信标里可释放的对象（几何 + 材质）。 */
export interface BeaconDrawable {
  geometry?: Disposable | null
  material?: Disposable | null
}

/**
 * 释放一条信标占用的 GPU 资源。
 *
 * @param objects 信标 group 里的每个 mesh
 * @param sharedGeometries 模块级共享几何集合（永不释放）
 */
export function disposeBeaconObjects(
  objects: ReadonlyArray<BeaconDrawable>,
  sharedGeometries: ReadonlySet<Disposable>,
): void {
  for (const object of objects) {
    const geometry = object.geometry
    if (geometry && !sharedGeometries.has(geometry)) geometry.dispose?.()
    object.material?.dispose?.()
  }
}
