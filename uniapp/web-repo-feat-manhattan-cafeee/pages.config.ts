import { defineUniPages } from '@uni-helper/vite-plugin-uni-pages'

export default defineUniPages({

  globalStyle: {
    backgroundColor: '@bgColor',
    backgroundColorBottom: '@bgColorBottom',
    backgroundColorTop: '#ffffff',
    backgroundTextStyle: '@bgTxtStyle',
    navigationBarBackgroundColor: '#ffffff',
    navigationBarTextStyle: '@navTxtStyle',
    navigationBarTitleText: 'Mobile',
    navigationStyle: 'custom',
  },
  tabBar: {
    backgroundColor: '@tabBgColor',
    borderStyle: '@tabBorderStyle',
    color: '@tabFontColor',
    selectedColor: '@tabSelectedColor',
    list: [
      {
        pagePath: 'pages/staff/index',
        text: 'Dashboard',
      },
      {
        pagePath: 'pages/staff/profile',
        text: 'Profile',
      },
    ],
  },
})
