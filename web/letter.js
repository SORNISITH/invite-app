// before the page is painted: the closed envelope, once for each invitation
(function(){var k="open "+location.pathname;try{if(sessionStorage.getItem(k)||location.hash||/lang=/.test(location.search))return}catch(e){}document.getElementById("letter").hidden=false;document.documentElement.classList.add("shut")})();
