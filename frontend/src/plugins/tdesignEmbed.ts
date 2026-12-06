import type { App } from 'vue'
import {
  Alert,
  Button,
  Checkbox,
  Drawer,
  Icon,
  ImageViewer,
  Input,
  InputNumber,
  Link,
  Loading,
  LoadingPlugin,
  MessagePlugin,
  Option,
  Popconfirm,
  Popup,
  Radio,
  RadioButton,
  RadioGroup,
  Select,
  Tag,
  Textarea,
  Tooltip,
} from 'tdesign-vue-next'

const EMBED_COMPONENTS = [
  Alert,
  Button,
  Checkbox,
  Drawer,
  Icon,
  ImageViewer,
  Input,
  InputNumber,
  Link,
  Loading,
  Option,
  Popconfirm,
  Popup,
  Radio,
  RadioButton,
  RadioGroup,
  Select,
  Tag,
  Textarea,
  Tooltip,
]

export function installEmbedTDesign(app: App): void {
  for (const comp of EMBED_COMPONENTS) {
    app.use(comp as any)
  }
  app.use(LoadingPlugin as any)
  app.use(MessagePlugin as any)
}
