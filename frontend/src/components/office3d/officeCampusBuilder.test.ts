import assert from 'node:assert/strict'
import test from 'node:test'
import * as THREE from 'three'

import { campusPlanForFloor } from './officeCampusModel.ts'
import {
  buildCampus,
  computeCampusBuildingBounds,
  drawRoomSign,
  SIGN_CANVAS_HEIGHT,
  SIGN_CANVAS_WIDTH,
} from './OfficeCampusBuilder.ts'
import type { OfficeZoneRef } from '../../api/officeCollaboration.ts'

function makeZones(count: number): OfficeZoneRef[] {
  const names = [
    '风帆科技（总公司）',
    '研发部',
    '市场部',
    '供应链与采购中心',
    '人力资源与行政部',
    '企业法务与内控合规部',
  ]
  return Array.from({ length: count }, (_, idx) => ({
    tenant_id: idx + 1,
    name: names[idx % names.length] as string,
    floor_no: 1,
    sort_order: idx,
    zone_color: ['#38bdf8', '#34d399', '#f59e0b', '#a78bfa', '#fb7185', '#60a5fa'][idx % 6],
    is_hq: idx === 0,
    total_members: idx === count - 1 && count >= 4 ? 0 : idx * 3 + 1,
    working_members: idx % 2,
    ai_seat_count: idx === 1 ? 2 : 0,
  }))
}

test('L1 园区防滞空几何契约：1/2/3/4/6 房间下全部套间 100% 落在主楼实心地板内部且零悬空', () => {
  // 注入最小 document.createElement('canvas') 桩，支持在纯 Node 环境构建完整 Campus Group
  const prevDoc = (globalThis as any).document
  ;(globalThis as any).document = {
    createElement(tag: string) {
      if (tag === 'canvas') {
        return {
          width: SIGN_CANVAS_WIDTH,
          height: SIGN_CANVAS_HEIGHT,
          getContext: () => null,
        }
      }
      return {}
    },
  }

  try {
    for (const roomCount of [1, 2, 3, 4, 6]) {
      const plan = campusPlanForFloor(makeZones(roomCount), 1)
      const bounds = computeCampusBuildingBounds(plan.rooms)

      const handle = buildCampus({
        rooms: plan.rooms,
        signLinesOf: (r) => ({
          title: r.name,
          subtitle: `${r.workingMembers} 人工作中 · 共 ${r.totalMembers} 人`,
          empty: '待入驻',
        }),
      })

      try {
        handle.root.updateMatrixWorld(true)
        const slab = handle.framingNode.getObjectByName('campus-hq-slab')
        const podium = handle.framingNode.getObjectByName('campus-podium-lower')
        const lawn = handle.root.getObjectByName('campus-park-lawn')
        assert.ok(slab && podium && lawn, `roomCount=${roomCount} 必须包含主楼地板、花岗岩基座与园林草坪`)

        const slabBox = new THREE.Box3().setFromObject(slab)
        const podiumBox = new THREE.Box3().setFromObject(podium)
        const lawnBox = new THREE.Box3().setFromObject(lawn)

        // 1. 主楼地板顶面必须严丝合缝位于 y=0，且被花岗岩基座与草坪层层向外包络
        assert.ok(Math.abs(slabBox.max.y - 0.0) < 1e-4, `主楼地板顶面必须为 y=0，实际 ${slabBox.max.y}`)
        assert.ok(podiumBox.min.x <= slabBox.min.x - 0.5 && podiumBox.max.x >= slabBox.max.x + 0.5)
        assert.ok(podiumBox.min.z <= slabBox.min.z - 0.5 && podiumBox.max.z >= slabBox.max.z + 0.5)
        assert.ok(lawnBox.min.x <= podiumBox.min.x - 2.0 && lawnBox.max.x >= podiumBox.max.x + 2.0)
        assert.ok(lawnBox.min.z <= podiumBox.min.z - 2.0 && lawnBox.max.z >= podiumBox.max.z + 2.0)

        // 2. 每一个部门房间的四壁与底板必须 100% 落在主楼地板平面内（四边留有 >= 2.0m 走廊余量），且底部紧贴 y=0 不悬空
        for (const r of handle.rooms) {
          const rMinX = r.room.rect.x - r.room.rect.width / 2
          const rMaxX = r.room.rect.x + r.room.rect.width / 2
          const rMinZ = r.room.rect.z - r.room.rect.depth / 2
          const rMaxZ = r.room.rect.z + r.room.rect.depth / 2

          assert.ok(
            rMinX >= slabBox.min.x + 2.0 && rMaxX <= slabBox.max.x - 2.0,
            `roomCount=${roomCount} 房间 ${r.room.name} X=[${rMinX}, ${rMaxX}] 超出主楼地板 [${slabBox.min.x}, ${slabBox.max.x}]`,
          )
          assert.ok(
            rMinZ >= slabBox.min.z + 2.0 && rMaxZ <= slabBox.max.z - 8.0,
            `roomCount=${roomCount} 房间 ${r.room.name} Z=[${rMinZ}, ${rMaxZ}] 超出主楼地板 [${slabBox.min.z}, ${slabBox.max.z}]`,
          )

          const roomBox = new THREE.Box3().setFromObject(r.group)
          assert.ok(
            roomBox.min.y >= -0.05 && roomBox.min.y <= 0.05,
            `房间 ${r.room.name} 底部必须接地 y≈0（杜绝悬空），实际 min.y=${roomBox.min.y}`,
          )
        }

        // 3. 前厅大堂纵深必须 >= 8.5m，容纳企业前台、洽谈区与茶水吧
        assert.ok(bounds.bldgMaxZ - bounds.roomsMaxZ >= 8.5)
      } finally {
        handle.dispose()
      }
    }
  } finally {
    ;(globalThis as any).document = prevDoc
  }
})

test('L1 门牌宽幅防截断契约：「风帆科技（总公司）」带 HQ 徽标时完整显示零省略号', () => {
  const plan = campusPlanForFloor(makeZones(3), 1)
  const hqRoom = plan.rooms[0]!
  const mockCanvas = {
    width: SIGN_CANVAS_WIDTH,
    height: SIGN_CANVAS_HEIGHT,
    getContext: () => ({
      clearRect() {},
      beginPath() {},
      moveTo() {},
      lineTo() {},
      quadraticCurveTo() {},
      closePath() {},
      fill() {},
      stroke() {},
      arc() {},
      fillText() {},
      // 按中文全角字符平均宽度约 0.96 * fontSize 估算测量宽度
      font: '700 42px sans-serif',
      measureText(text: string) {
        const m = this.font.match(/(\d+)px/)
        const px = m ? Number(m[1]) : 42
        return { width: [...text].length * px * 0.95 }
      },
    }),
  } as unknown as HTMLCanvasElement

  const shown = drawRoomSign(
    mockCanvas,
    hqRoom,
    { title: '风帆科技（总公司）', subtitle: '0 人工作中 · 共 1 人', empty: '' },
    '#38bdf8',
  )
  assert.equal(shown, '风帆科技（总公司）', '总部全称不得被截断为省略号')
})
