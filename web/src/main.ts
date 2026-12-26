import { createApp } from 'vue'
import { createPinia } from 'pinia'
import {
  ElDialog, ElForm, ElFormItem, ElIcon, ElInput, ElInputNumber, ElLoading, ElTooltip
} from 'element-plus'
import 'element-plus/es/components/dialog/style/css'
import 'element-plus/es/components/form/style/css'
import 'element-plus/es/components/form-item/style/css'
import 'element-plus/es/components/icon/style/css'
import 'element-plus/es/components/input/style/css'
import 'element-plus/es/components/input-number/style/css'
import 'element-plus/es/components/loading/style/css'
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'
import 'element-plus/es/components/tooltip/style/css'
import App from './App.vue'
import { initFocusGuard } from '@/utils/focusGuard'
import '@/styles/global.css'

const app = createApp(App)
app.use(createPinia())
for (const comp of [ElDialog, ElForm, ElFormItem, ElIcon, ElInput, ElInputNumber, ElTooltip, ElLoading]) {
  app.use(comp)
}
initFocusGuard()
app.mount('#app')
