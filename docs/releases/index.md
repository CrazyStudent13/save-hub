---
title: 发布记录
outline: false
aside: false
---

# 发布记录

这里按版本记录 SaveHub 的变化、验收方式和已知限制。左侧是按版本排列的时间线；点版本号会打开对应的版本说明。同一小版本系列折叠在所属中版本下面。

新增版本只需要在 `docs/releases/` 里添加一个 `vX.Y.Z.md`，版本一览和左侧时间线会自动更新；写法见 [发布记录维护](/development/releasing)。

<script setup>
import { data as releases } from './releases.data.js'
</script>

<ReleaseOverview :releases="releases" />
