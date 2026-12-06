/**
 * Lightweight TDesign icon bridge backed by the local offline SVG sprite
 * (`/tdesign-icons/0.4.1/fonts/index.js`), eliminating 3.8+ MB of unused AST
 * icon component modules from `tdesign-icons-vue-next` (Task 214 / A120).
 */
import { defineComponent, h, type App } from 'vue'
// Import ONLY the ~4 KB SVG-sprite Icon component directly from the submodule
// (bypassing `tdesign-icons-vue-next/esm/index.js` which bundles 1,400+ AST icons).
// @ts-ignore submodule has runtime ESM without standalone .d.ts
import SpriteIcon from 'tdesign-icons-vue-next/esm/svg-sprite/index.js'

export const Icon = SpriteIcon as any
export const IconFont = SpriteIcon as any
export const manifest: Array<{ stem: string; icon: string }> = []
export const GlobalIconConfig = {}

function createSpriteNamedIcon(kebabName: string, pascalName: string) {
  const comp = defineComponent({
    name: pascalName,
    inheritAttrs: false,
    props: {
      size: { type: [String, Number], default: undefined },
      onClick: { type: Function, default: undefined },
    },
    setup(props, { attrs }) {
      return () =>
        h(SpriteIcon as any, {
          ...attrs,
          name: kebabName,
          ...(props.size !== undefined ? { size: props.size } : {}),
          ...(props.onClick ? { onClick: props.onClick } : {}),
        })
    },
  })
  ;(comp as any).install = (app: App) => {
    app.component(pascalName, comp)
  }
  return comp
}

// Complete union of named icons imported by `tdesign-vue-next` internal components and `frontend/src/*`.
export const AddIcon = createSpriteNamedIcon('add', 'AddIcon')
export const AddRectangleIcon = createSpriteNamedIcon('add-rectangle', 'AddRectangleIcon')
export const ArrowTriangleDownFilledIcon = createSpriteNamedIcon('arrow-triangle-down-filled', 'ArrowTriangleDownFilledIcon')
export const ArrowTriangleUpFilledIcon = createSpriteNamedIcon('arrow-triangle-up-filled', 'ArrowTriangleUpFilledIcon')
export const BacktopIcon = createSpriteNamedIcon('backtop', 'BacktopIcon')
export const BookIcon = createSpriteNamedIcon('book', 'BookIcon')
export const BrowseIcon = createSpriteNamedIcon('browse', 'BrowseIcon')
export const BrowseOffIcon = createSpriteNamedIcon('browse-off', 'BrowseOffIcon')
export const CalendarIcon = createSpriteNamedIcon('calendar', 'CalendarIcon')
export const CaretRightSmallIcon = createSpriteNamedIcon('caret-right-small', 'CaretRightSmallIcon')
export const ChartIcon = createSpriteNamedIcon('chart', 'ChartIcon')
export const ChatIcon = createSpriteNamedIcon('chat', 'ChatIcon')
export const CheckCircleFilledIcon = createSpriteNamedIcon('check-circle-filled', 'CheckCircleFilledIcon')
export const CheckCircleIcon = createSpriteNamedIcon('check-circle', 'CheckCircleIcon')
export const CheckIcon = createSpriteNamedIcon('check', 'CheckIcon')
export const CodeIcon = createSpriteNamedIcon('code', 'CodeIcon')
export const DataIcon = createSpriteNamedIcon('data', 'DataIcon')
export const ForkIcon = createSpriteNamedIcon('fork', 'ForkIcon')
export const HeartIcon = createSpriteNamedIcon('heart', 'HeartIcon')
export const LayersIcon = createSpriteNamedIcon('layers', 'LayersIcon')
export const RobotIcon = createSpriteNamedIcon('robot', 'RobotIcon')
export const ToolsIcon = createSpriteNamedIcon('tools', 'ToolsIcon')
export const UserCheckedIcon = createSpriteNamedIcon('user-checked', 'UserCheckedIcon')
export const UsergroupIcon = createSpriteNamedIcon('usergroup', 'UsergroupIcon')
export const ChevronDownIcon = createSpriteNamedIcon('chevron-down', 'ChevronDownIcon')
export const ChevronLeftDoubleIcon = createSpriteNamedIcon('chevron-left-double', 'ChevronLeftDoubleIcon')
export const ChevronLeftIcon = createSpriteNamedIcon('chevron-left', 'ChevronLeftIcon')
export const ChevronRightCircleIcon = createSpriteNamedIcon('chevron-right-circle', 'ChevronRightCircleIcon')
export const ChevronRightDoubleIcon = createSpriteNamedIcon('chevron-right-double', 'ChevronRightDoubleIcon')
export const ChevronRightIcon = createSpriteNamedIcon('chevron-right', 'ChevronRightIcon')
export const ChevronUpIcon = createSpriteNamedIcon('chevron-up', 'ChevronUpIcon')
export const CloseCircleFilledIcon = createSpriteNamedIcon('close-circle-filled', 'CloseCircleFilledIcon')
export const CloseIcon = createSpriteNamedIcon('close', 'CloseIcon')
export const CopyIcon = createSpriteNamedIcon('copy', 'CopyIcon')
export const DeleteIcon = createSpriteNamedIcon('delete', 'DeleteIcon')
export const DownloadIcon = createSpriteNamedIcon('download', 'DownloadIcon')
export const EditIcon = createSpriteNamedIcon('edit', 'EditIcon')
export const Edit1Icon = createSpriteNamedIcon('edit-1', 'Edit1Icon')
export const EllipsisIcon = createSpriteNamedIcon('ellipsis', 'EllipsisIcon')
export const ErrorCircleFilledIcon = createSpriteNamedIcon('error-circle-filled', 'ErrorCircleFilledIcon')
export const ErrorCircleIcon = createSpriteNamedIcon('error-circle', 'ErrorCircleIcon')
export const ErrorIcon = createSpriteNamedIcon('error', 'ErrorIcon')
export const FileAddIcon = createSpriteNamedIcon('file-add', 'FileAddIcon')
export const FileCopyIcon = createSpriteNamedIcon('file-copy', 'FileCopyIcon')
export const FileExcelIcon = createSpriteNamedIcon('file-excel', 'FileExcelIcon')
export const FileIcon = createSpriteNamedIcon('file', 'FileIcon')
export const FilePdfIcon = createSpriteNamedIcon('file-pdf', 'FilePdfIcon')
export const FilePowerpointIcon = createSpriteNamedIcon('file-powerpoint', 'FilePowerpointIcon')
export const FileWordIcon = createSpriteNamedIcon('file-word', 'FileWordIcon')
export const FilterIcon = createSpriteNamedIcon('filter', 'FilterIcon')
export const FolderAddIcon = createSpriteNamedIcon('folder-add', 'FolderAddIcon')
export const FolderIcon = createSpriteNamedIcon('folder', 'FolderIcon')
export const HelpCircleFilledIcon = createSpriteNamedIcon('help-circle-filled', 'HelpCircleFilledIcon')
export const ImageErrorIcon = createSpriteNamedIcon('image-error', 'ImageErrorIcon')
export const ImageIcon = createSpriteNamedIcon('image', 'ImageIcon')
export const InfoCircleFilledIcon = createSpriteNamedIcon('info-circle-filled', 'InfoCircleFilledIcon')
export const LinkIcon = createSpriteNamedIcon('link', 'LinkIcon')
export const MinusRectangleIcon = createSpriteNamedIcon('minus-rectangle', 'MinusRectangleIcon')
export const MirrorIcon = createSpriteNamedIcon('mirror', 'MirrorIcon')
export const PageFirstIcon = createSpriteNamedIcon('page-first', 'PageFirstIcon')
export const PageLastIcon = createSpriteNamedIcon('page-last', 'PageLastIcon')
export const PlayCircleIcon = createSpriteNamedIcon('play-circle', 'PlayCircleIcon')
export const RefreshIcon = createSpriteNamedIcon('refresh', 'RefreshIcon')
export const RemoveIcon = createSpriteNamedIcon('remove', 'RemoveIcon')
export const RotationIcon = createSpriteNamedIcon('rotation', 'RotationIcon')
export const RoundIcon = createSpriteNamedIcon('round', 'RoundIcon')
export const SearchIcon = createSpriteNamedIcon('search', 'SearchIcon')
export const SettingIcon = createSpriteNamedIcon('setting', 'SettingIcon')
export const StarFilledIcon = createSpriteNamedIcon('star-filled', 'StarFilledIcon')
export const TimeFilledIcon = createSpriteNamedIcon('time-filled', 'TimeFilledIcon')
export const TimeIcon = createSpriteNamedIcon('time', 'TimeIcon')
export const UploadIcon = createSpriteNamedIcon('upload', 'UploadIcon')
export const VideoIcon = createSpriteNamedIcon('video', 'VideoIcon')
export const ZoomInIcon = createSpriteNamedIcon('zoom-in', 'ZoomInIcon')
export const ZoomOutIcon = createSpriteNamedIcon('zoom-out', 'ZoomOutIcon')

export default Icon
