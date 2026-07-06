document.addEventListener('alpine:after-hijack', function() {
  var main = document.getElementById('main-content');
  if (main && main.dataset.pageTitle) {
    document.title = main.dataset.pageTitle;
  }
  window.scrollTo(0, 0);
});
